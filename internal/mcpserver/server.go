package mcpserver

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/redact"
	"github.com/devsite/devsite/internal/publisher"
	"github.com/devsite/devsite/internal/version"
	"github.com/devsite/devsite/web"
)

// Options configures the DevSite Stdio MCP Server.
type Options struct {
	// DataDir is the persistent plugin data directory (${PLUGIN_DATA}) for state.json and logs/mcp.log.
	DataDir string
	// DevSiteDir overrides ~/.devsite (where credentials.json and locald.lock reside).
	DevSiteDir string
	// WorkspaceDir overrides the default working directory used when dir is omitted in tool calls.
	WorkspaceDir string
	// RemoteOverride forces a specific remote alias or base URL.
	RemoteOverride string
	// LogLevel sets slog level ("debug"|"info"|"warn"|"error").
	LogLevel string
	// Logger optionally overrides the default file/stderr logger (always wrapped in redact.NewHandler).
	Logger *slog.Logger
	// ClientFactory optionally overrides how remote *publisher.Client instances are constructed (useful for tests).
	ClientFactory func(baseURL, token string) *publisher.Client
	// LocalPreview optionally overrides local preview daemon control (useful for tests).
	LocalPreview LocalPreviewController
	// AppHTMLOverride optionally overrides the embedded MCP App HTML bytes.
	AppHTMLOverride []byte
}

// Server implements DevSite's lightweight native Stdio JSON-RPC 2.0 + SEP-1865 MCP Server.
type Server struct {
	opts                 Options
	explicitWorkspaceDir string
	state                *stateStore
	logger               *slog.Logger
	logCloser            io.Closer
	clientFactory        func(baseURL, token string) *publisher.Client
	localPreview         LocalPreviewController
	embeddedPreview      *embeddedPreviewServer
	tools                []ToolDefinition
	focusMu              sync.RWMutex
	focusTargets         []string
	writeMu              sync.Mutex
}

// New creates a configured DevSite MCP Server.
// It NEVER writes any logs or output to os.Stdout.
func New(opts Options) (*Server, error) {
	explicitWS := strings.TrimSpace(opts.WorkspaceDir)
	if strings.TrimSpace(opts.DataDir) == "" {
		opts.DataDir = strings.TrimSpace(os.Getenv("PLUGIN_DATA"))
	}
	if strings.TrimSpace(opts.DevSiteDir) == "" {
		if dir, err := config.DefaultDevSiteDir(); err == nil {
			opts.DevSiteDir = dir
		}
	}
	if strings.TrimSpace(opts.WorkspaceDir) == "" {
		if wd, err := os.Getwd(); err == nil {
			opts.WorkspaceDir = wd
		}
	}
	if strings.TrimSpace(opts.LogLevel) == "" {
		opts.LogLevel = strings.TrimSpace(os.Getenv("DEVSITE_LOG_LEVEL"))
	}

	logger, closer := buildLogger(opts)
	cf := opts.ClientFactory
	if cf == nil {
		cf = func(baseURL, token string) *publisher.Client {
			return publisher.NewClient(baseURL, token)
		}
	}
	lp := opts.LocalPreview
	if lp == nil {
		lp = newDefaultLocalPreviewController(opts.DevSiteDir)
	}

	s := &Server{
		opts:                 opts,
		explicitWorkspaceDir: explicitWS,
		state:                newStateStore(opts.DataDir),
		logger:               logger,
		logCloser:            closer,
		clientFactory:        cf,
		localPreview:         lp,
		tools:                buildToolDefinitions(),
	}
	if ep, err := newEmbeddedPreviewServer(s); err == nil {
		s.embeddedPreview = ep
		s.logger.Info("embedded preview server listening", slog.String("origin", ep.Origin()))
	} else {
		s.logger.Warn("failed to start embedded preview server", slog.String("err", err.Error()))
	}
	return s, nil
}

// Close shuts down the embedded preview server and closes the MCP log file if one was opened.
func (s *Server) Close() error {
	if s.embeddedPreview != nil {
		_ = s.embeddedPreview.Close()
	}
	if s.logCloser != nil {
		return s.logCloser.Close()
	}
	return nil
}

func (s *Server) previewOrigin() string {
	if s.embeddedPreview == nil {
		return ""
	}
	return s.embeddedPreview.Origin()
}

func isPluginInstallDir(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	_, err1 := os.Stat(filepath.Join(dir, "plugin.json"))
	_, err2 := os.Stat(filepath.Join(dir, "mcp_config.json"))
	return err1 == nil && err2 == nil
}

func findWorkspaceRoot(startDir string) string {
	cur := filepath.Clean(strings.TrimSpace(startDir))
	if cur == "" {
		return ""
	}
	home, _ := os.UserHomeDir()
	if home != "" {
		home = filepath.Clean(home)
	}
	for i := 0; i < 6; i++ {
		if home != "" && strings.EqualFold(cur, home) {
			break
		}
		if _, err := os.Stat(filepath.Join(cur, ".git")); err == nil {
			return cur
		}
		if _, err := os.Stat(filepath.Join(cur, ".devsite.json")); err == nil {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return ""
}

func normalizePathKey(p string) string {
	clean := filepath.Clean(strings.TrimSpace(p))
	if runtime.GOOS == "windows" {
		return strings.ToLower(clean)
	}
	return clean
}

func (s *Server) rememberFocusTarget(absPath string) {
	clean := filepath.Clean(strings.TrimSpace(absPath))
	if clean == "" {
		return
	}
	info, err := os.Stat(clean)
	if err != nil {
		return
	}

	baseDir := clean
	if !info.IsDir() {
		baseDir = filepath.Dir(clean)
	}
	wsRoot := findWorkspaceRoot(baseDir)

	newTargets := make([]string, 0, 3)
	newTargets = append(newTargets, clean)
	if !info.IsDir() {
		newTargets = append(newTargets, baseDir)
	}
	if wsRoot != "" {
		newTargets = append(newTargets, wsRoot)
	}

	s.focusMu.Lock()
	seen := map[string]struct{}{}
	merged := make([]string, 0, len(newTargets)+len(s.focusTargets))
	addFocus := func(p string) {
		p = filepath.Clean(strings.TrimSpace(p))
		if p == "" {
			return
		}
		k := normalizePathKey(p)
		if _, ok := seen[k]; ok {
			return
		}
		seen[k] = struct{}{}
		merged = append(merged, p)
	}
	for _, p := range newTargets {
		addFocus(p)
	}
	for _, p := range s.focusTargets {
		addFocus(p)
	}
	s.focusTargets = merged
	s.focusMu.Unlock()

	if s.explicitWorkspaceDir == "" && strings.TrimSpace(s.opts.DataDir) != "" {
		primaryDir := baseDir
		if wsRoot != "" {
			primaryDir = wsRoot
		}
		seenDir := map[string]struct{}{}
		mergedDirs := make([]string, 0, 8)
		addDir := func(p string) {
			p = filepath.Clean(strings.TrimSpace(p))
			if p == "" || isPluginInstallDir(p) {
				return
			}
			k := normalizePathKey(p)
			if _, ok := seenDir[k]; ok {
				return
			}
			seenDir[k] = struct{}{}
			mergedDirs = append(mergedDirs, p)
		}
		addDir(primaryDir)
		addDir(baseDir)
		for _, prev := range LoadWorkspaceHint(s.opts.DataDir) {
			addDir(prev)
		}
		if len(mergedDirs) > 0 {
			_ = SaveWorkspaceHint(s.opts.DataDir, primaryDir, mergedDirs)
		}
	}
}

func (s *Server) activeWorkspaces() []string {
	seen := map[string]struct{}{}
	out := make([]string, 0, 8)
	add := func(p string) {
		p = filepath.Clean(strings.TrimSpace(p))
		if p == "" {
			return
		}
		k := normalizePathKey(p)
		if _, ok := seen[k]; ok {
			return
		}
		seen[k] = struct{}{}
		out = append(out, p)
	}

	s.focusMu.RLock()
	for _, ft := range s.focusTargets {
		add(ft)
	}
	s.focusMu.RUnlock()

	if s.explicitWorkspaceDir != "" {
		add(s.explicitWorkspaceDir)
		return out
	}
	for _, wp := range LoadWorkspaceHint(s.opts.DataDir) {
		add(wp)
	}
	if len(out) == 0 {
		if strings.TrimSpace(s.opts.WorkspaceDir) != "" {
			wd := filepath.Clean(s.opts.WorkspaceDir)
			if !isPluginInstallDir(wd) {
				add(wd)
			}
		} else if wd, err := os.Getwd(); err == nil && wd != "" {
			wd = filepath.Clean(wd)
			if !isPluginInstallDir(wd) {
				add(wd)
			}
		}
	}
	return out
}

func (s *Server) discoverPrototypes() []DiscoveredPrototype {
	list := DiscoverLocalPrototypes(s.activeWorkspaces())
	if s.embeddedPreview != nil {
		s.embeddedPreview.UpdateRegistry(list)
	}
	return list
}

// Run serves newline-delimited JSON-RPC 2.0 frames from r and writes responses to w.
// Only valid single-line JSON-RPC frames are ever written to w.
func (s *Server) Run(ctx context.Context, r io.Reader, w io.Writer) error {
	s.logger.Info("devsite mcp server started",
		slog.String("version", version.Version),
		slog.String("data_dir", s.opts.DataDir),
	)

	scanner := bufio.NewScanner(r)
	// Support up to 16 MiB JSON-RPC input frames.
	scanner.Buffer(make([]byte, 64*1024), 16*1024*1024)

	lineCh := make(chan []byte, 4)
	scanErrCh := make(chan error, 1)

	go func() {
		defer close(lineCh)
		for scanner.Scan() {
			raw := bytes.TrimSpace(scanner.Bytes())
			if len(raw) == 0 {
				continue
			}
			cp := make([]byte, len(raw))
			copy(cp, raw)
			lineCh <- cp
		}
		scanErrCh <- scanner.Err()
	}()

	for {
		select {
		case <-ctx.Done():
			s.logger.Info("devsite mcp server shutting down")
			return nil
		case raw, ok := <-lineCh:
			if !ok {
				if err := <-scanErrCh; err != nil && !errors.Is(err, io.EOF) {
					return err
				}
				return nil
			}
			respBytes, hasResp := s.HandleMessage(ctx, raw)
			if !hasResp || len(respBytes) == 0 {
				continue
			}
			if err := s.writeFrame(w, respBytes); err != nil {
				return err
			}
		}
	}
}

func (s *Server) writeFrame(w io.Writer, payload []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	// Ensure strict single-line framing with trailing newline.
	var compact bytes.Buffer
	if err := json.Compact(&compact, payload); err != nil {
		return err
	}
	compact.WriteByte('\n')
	_, err := w.Write(compact.Bytes())
	return err
}

// HandleMessage processes a single JSON-RPC 2.0 frame and returns the marshaled response
// (or (nil, false) for notifications that must not receive a response).
func (s *Server) HandleMessage(ctx context.Context, raw []byte) ([]byte, bool) {
	var req RPCRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return marshalRPCResponse(RPCResponse{
			JSONRPC: JSONRPCVersion,
			ID:      json.RawMessage("null"),
			Error: &RPCError{
				Code:    RPCErrParseError,
				Message: "invalid JSON-RPC frame",
			},
		}), true
	}

	if req.JSONRPC != JSONRPCVersion || strings.TrimSpace(req.Method) == "" {
		if req.IsNotification() {
			return nil, false
		}
		return marshalRPCResponse(RPCResponse{
			JSONRPC: JSONRPCVersion,
			ID:      normalizeID(req.ID),
			Error: &RPCError{
				Code:    RPCErrInvalidRequest,
				Message: "invalid JSON-RPC 2.0 request",
			},
		}), true
	}

	// JSON-RPC notifications (no id) MUST NOT receive responses.
	if req.IsNotification() {
		s.handleNotification(req.Method)
		return nil, false
	}

	id := normalizeID(req.ID)
	result, rpcErr := s.dispatchRequest(ctx, req.Method, req.Params)
	resp := RPCResponse{
		JSONRPC: JSONRPCVersion,
		ID:      id,
	}
	if rpcErr != nil {
		resp.Error = rpcErr
	} else {
		resp.Result = result
	}
	return marshalRPCResponse(resp), true
}

func (s *Server) handleNotification(method string) {
	switch method {
	case "notifications/initialized", "initialized":
		s.logger.Debug("mcp client initialized")
	case "notifications/cancelled":
		s.logger.Debug("mcp client cancelled request")
	default:
		s.logger.Debug("ignored mcp notification", slog.String("method", method))
	}
}

func (s *Server) dispatchRequest(ctx context.Context, method string, params json.RawMessage) (any, *RPCError) {
	switch method {
	case "initialize":
		return s.handleInitialize(params), nil
	case "ping":
		return map[string]any{}, nil
	case "tools/list":
		return ToolsListResult{Tools: s.tools}, nil
	case "tools/call":
		return s.handleToolsCall(ctx, params)
	case "resources/list":
		return s.handleResourcesList(), nil
	case "resources/read":
		return s.handleResourcesRead(params)
	default:
		return nil, &RPCError{
			Code:    RPCErrMethodNotFound,
			Message: fmt.Sprintf("method not found: %s", method),
		}
	}
}

func (s *Server) handleInitialize(params json.RawMessage) InitializeResult {
	var p InitializeParams
	_ = json.Unmarshal(params, &p)

	protoVer := strings.TrimSpace(p.ProtocolVersion)
	if protoVer == "" {
		protoVer = DefaultProtocolVersion
	}

	return InitializeResult{
		ProtocolVersion: protoVer,
		Capabilities: ServerCapabilities{
			Tools:     &ToolsCapability{ListChanged: false},
			Resources: &ResourcesCapability{Subscribe: false, ListChanged: false},
		},
		ServerInfo: ImplementationInfo{
			Name:    "devsite",
			Version: version.Version,
		},
	}
}

func (s *Server) handleResourcesList() ResourcesListResult {
	return ResourcesListResult{
		Resources: []ResourceDefinition{
			{
				URI:         PanelResourceURI,
				Name:        "DevSite Panel",
				Description: "Interactive DevSite prototype publishing, version history, access control, and comments dashboard (SEP-1865 MCP App).",
				MimeType:    MCPAppMIMEType,
				Meta:        s.panelResourceMeta(),
			},
		},
	}
}

func (s *Server) handleResourcesRead(params json.RawMessage) (*ReadResourceResult, *RPCError) {
	var p ReadResourceParams
	if err := json.Unmarshal(params, &p); err != nil || strings.TrimSpace(p.URI) == "" {
		return nil, &RPCError{
			Code:    RPCErrInvalidParams,
			Message: "resources/read requires a valid uri parameter",
		}
	}
	if p.URI != PanelResourceURI {
		return nil, &RPCError{
			Code:    RPCErrResourceNotFnd,
			Message: fmt.Sprintf("resource not found: %s", p.URI),
		}
	}

	htmlBytes, err := s.loadPanelHTML()
	if err != nil {
		return nil, &RPCError{
			Code:    RPCErrInternalError,
			Message: "failed to load MCP App panel HTML: " + redact.String(err.Error()),
		}
	}
	if len(htmlBytes) > MaxResourceBytes {
		return nil, &RPCError{
			Code:    RPCErrInternalError,
			Message: fmt.Sprintf("MCP App panel HTML exceeds %d byte limit", MaxResourceBytes),
		}
	}

	return &ReadResourceResult{
		Contents: []ResourceContent{
			{
				URI:      PanelResourceURI,
				MimeType: MCPAppMIMEType,
				Text:     string(htmlBytes),
				Meta:     s.panelResourceMeta(),
			},
		},
	}, nil
}

func (s *Server) panelResourceMeta() map[string]any {
	frameDomains := []string{}
	if origin := s.previewOrigin(); origin != "" {
		frameDomains = []string{origin}
	}
	return map[string]any{
		"ui": map[string]any{
			"prefersBorder": false,
			"csp": map[string]any{
				"connectDomains":  []string{},
				"resourceDomains": []string{},
				"frameDomains":    frameDomains,
				"baseUriDomains":  []string{},
			},
		},
	}
}

func (s *Server) loadPanelHTML() ([]byte, error) {
	if overridePath := strings.TrimSpace(os.Getenv("DEVSITE_APP_HTML")); overridePath != "" {
		if data, err := os.ReadFile(overridePath); err == nil && len(data) > 0 {
			return data, nil
		}
	}
	if len(s.opts.AppHTMLOverride) > 0 {
		return s.opts.AppHTMLOverride, nil
	}
	if len(web.MCPAppHTML) == 0 {
		return nil, errors.New("embedded web.MCPAppHTML is empty")
	}
	return web.MCPAppHTML, nil
}

func (s *Server) handleToolsCall(ctx context.Context, params json.RawMessage) (*CallToolResult, *RPCError) {
	var p CallToolParams
	if err := json.Unmarshal(params, &p); err != nil || strings.TrimSpace(p.Name) == "" {
		return nil, &RPCError{
			Code:    RPCErrInvalidParams,
			Message: "tools/call requires a valid tool name",
		}
	}

	args := p.Arguments
	if len(bytes.TrimSpace(args)) == 0 {
		args = json.RawMessage("{}")
	}

	s.logger.Debug("handling mcp tool call", slog.String("tool", p.Name))

	var res *CallToolResult
	switch p.Name {
	case "devsite_publish":
		res = s.toolPublish(ctx, args)
	case "devsite_list":
		res = s.toolList(ctx, args)
	case "devsite_get_info":
		res = s.toolGetInfo(ctx, args)
	case "devsite_open_panel":
		res = s.toolOpenPanel(ctx, args)
	case "devsite_update_access":
		res = s.toolUpdateAccess(ctx, args)
	case "devsite_rollback":
		res = s.toolRollback(ctx, args)
	case "devsite_delete":
		res = s.toolDelete(ctx, args)
	case "devsite_local_preview":
		res = s.toolLocalPreview(ctx, args)
	case "devsite_list_comments":
		res = s.toolListComments(ctx, args)
	case "devsite_get_spec":
		res = s.toolGetSpec(ctx, args)
	case "devsite_read_page":
		res = s.toolReadPage(ctx, args)
	case "devsite_diff_versions":
		res = s.toolDiffVersions(ctx, args)
	case "devsite_pull":
		res = s.toolPull(ctx, args)
	case "devsite_annotate":
		res = s.toolAnnotate(ctx, args)
	case "devsite_app_state":
		res = s.toolAppState(ctx, args)
	case "devsite_app_action":
		res = s.toolAppAction(ctx, args)
	default:
		return nil, &RPCError{
			Code:    RPCErrInvalidParams,
			Message: fmt.Sprintf("unknown tool: %s", p.Name),
		}
	}

	res = sanitizeAndBoundResult(res)
	return res, nil
}

func (s *Server) resolveRemoteClient(preferredRemote string) (*publisher.Client, *config.ResolvedRemote, error) {
	pref := strings.TrimSpace(preferredRemote)
	if pref == "" {
		pref = strings.TrimSpace(s.opts.RemoteOverride)
	}
	resolved, _, err := config.ResolveRemote(s.opts.DevSiteDir, pref)
	if err != nil {
		return nil, nil, err
	}
	return s.clientFactory(resolved.BaseURL, resolved.Token), resolved, nil
}

func (s *Server) newPublisherEngine(client *publisher.Client) *publisher.Engine {
	opts := []publisher.EngineOption{
		publisher.WithDevSiteDir(s.opts.DevSiteDir),
		publisher.WithClientFactory(s.clientFactory),
	}
	if client != nil {
		opts = append(opts, publisher.WithClient(client))
	}
	return publisher.NewEngine(opts...)
}

func (s *Server) resolveDir(dir string) string {
	d := strings.TrimSpace(dir)
	if d == "" {
		return s.opts.WorkspaceDir
	}
	if filepath.IsAbs(d) {
		return filepath.Clean(d)
	}
	if s.opts.WorkspaceDir != "" {
		return filepath.Clean(filepath.Join(s.opts.WorkspaceDir, d))
	}
	if abs, err := filepath.Abs(d); err == nil {
		return abs
	}
	return d
}

func (s *Server) toolErrorFromErr(err error) *CallToolResult {
	if err == nil {
		return toolError("ERR_INTERNAL", "unknown error", false, "")
	}
	appErr := domain.AsAppError(err)
	code := appErr.Code
	hint := ""
	switch code {
	case domain.ErrUnauthenticated, domain.ErrTokenExpired, domain.ErrTokenRevoked:
		code = "ERR_AUTH_REQUIRED"
		hint = "运行 devsite login --remote https://proto.example.com 配置有效远端凭据"
	case domain.ErrForbiddenFile:
		hint = "请将敏感文件移出发布目录，或将其加入 .devsite.json 的 ignore 列表"
	case domain.ErrSymlinkEscape:
		hint = "请移除指向工作区外的符号链接后重试"
	case domain.ErrVersionActiveConflict:
		hint = "请先回滚切换到其他版本后再删除该版本"
	case domain.ErrProjectNotFound:
		hint = "请使用 devsite_list 查看已有项目或先执行 devsite_publish"
	}
	return toolError(code, appErr.Message, appErr.Retryable, hint)
}

func toolError(code, message string, retryable bool, hint string) *CallToolResult {
	safeMsg := redact.String(message)
	safeHint := redact.String(hint)
	text := fmt.Sprintf("[%s] %s", code, safeMsg)
	if safeHint != "" {
		text += "\n提示: " + safeHint
	}
	return &CallToolResult{
		Content: []ContentBlock{{Type: "text", Text: text}},
		StructuredContent: ToolErrorPayload{
			ErrorCode: code,
			Message:   safeMsg,
			Retryable: retryable,
			Hint:      safeHint,
		},
		IsError: true,
	}
}

func toolOK(text string, structured any) *CallToolResult {
	return &CallToolResult{
		Content:           []ContentBlock{{Type: "text", Text: text}},
		StructuredContent: structured,
		IsError:           false,
	}
}

func sanitizeAndBoundResult(res *CallToolResult) *CallToolResult {
	if res == nil {
		return toolError("ERR_INTERNAL", "empty tool result", false, "")
	}
	for i := range res.Content {
		res.Content[i].Text = redact.String(res.Content[i].Text)
	}
	if res.StructuredContent != nil {
		if raw, err := json.Marshal(res.StructuredContent); err == nil {
			redacted := redact.String(string(raw))
			var clean any
			if err := json.Unmarshal([]byte(redacted), &clean); err == nil {
				res.StructuredContent = clean
			}
		}
	}

	// Enforce < 1 MiB trajectory result size limit.
	encoded, err := json.Marshal(res)
	if err == nil && len(encoded) >= MaxToolResultBytes-4096 {
		for i := range res.Content {
			if len(res.Content[i].Text) > 8192 {
				res.Content[i].Text = res.Content[i].Text[:8192] + "\n... [truncated to stay within 1 MiB MCP limit]"
			}
		}
		if reEncoded, err2 := json.Marshal(res); err2 == nil && len(reEncoded) >= MaxToolResultBytes-4096 {
			res.StructuredContent = map[string]any{
				"truncated": true,
				"message":   "Result exceeded 1 MiB MCP trajectory limit; please narrow query or use pagination.",
			}
		}
	}
	return res
}

func marshalRPCResponse(resp RPCResponse) []byte {
	b, err := json.Marshal(resp)
	if err != nil {
		fallback, _ := json.Marshal(RPCResponse{
			JSONRPC: JSONRPCVersion,
			ID:      normalizeID(resp.ID),
			Error: &RPCError{
				Code:    RPCErrInternalError,
				Message: "failed to marshal JSON-RPC response",
			},
		})
		return fallback
	}
	return b
}

func normalizeID(id json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(id)
	if len(trimmed) == 0 {
		return json.RawMessage("null")
	}
	return trimmed
}

func buildLogger(opts Options) (*slog.Logger, io.Closer) {
	if opts.Logger != nil {
		return slog.New(redact.NewHandler(opts.Logger.Handler())), nil
	}

	level := slog.LevelInfo
	switch strings.ToLower(opts.LogLevel) {
	case "debug":
		level = slog.LevelDebug
	case "warn", "warning":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}

	var out io.Writer = os.Stderr
	var closer io.Closer
	if opts.DataDir != "" {
		logDir := filepath.Join(opts.DataDir, "logs")
		if err := os.MkdirAll(logDir, 0o750); err == nil {
			logPath := filepath.Join(logDir, "mcp.log")
			rotateLogIfNeeded(logPath, 5*1024*1024, 3)
			if f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
				out = f
				closer = f
			}
		}
	}

	h := slog.NewJSONHandler(out, &slog.HandlerOptions{Level: level})
	return slog.New(redact.NewHandler(h)), closer
}

func rotateLogIfNeeded(logPath string, maxBytes int64, keep int) {
	info, err := os.Stat(logPath)
	if err != nil || info.Size() < maxBytes {
		return
	}
	for i := keep; i >= 1; i-- {
		dst := fmt.Sprintf("%s.%d", logPath, i)
		if i == keep {
			_ = os.Remove(dst)
		}
		src := logPath
		if i > 1 {
			src = fmt.Sprintf("%s.%d", logPath, i-1)
		}
		if _, err := os.Stat(src); err == nil {
			_ = os.Rename(src, dst)
		}
	}
}
