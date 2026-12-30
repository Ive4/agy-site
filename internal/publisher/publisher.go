package publisher

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/domain"
)

// PublishPlan describes the resolved local scan and remote CAS plan before uploading blobs.
type PublishPlan struct {
	UploadSessionID string              `json:"upload_session_id"`
	ProjectSlug     string              `json:"project_slug"`
	SourceType      domain.SourceType   `json:"source_type"`
	EntryPath       string              `json:"entry_path"`
	Files           []FileManifestEntry `json:"files"`
	MissingBlobs    []string            `json:"missing_blobs"`
	ReusedBlobs     int                 `json:"reused_blobs"`
	UploadBytes     int64               `json:"upload_bytes"`
	TotalBytes      int64               `json:"total_bytes"`
	ManifestSHA256  string              `json:"manifest_sha256"`
	Warnings        []PreflightWarning  `json:"warnings"`
}

// PublishOptions configures one-click publishing.
type PublishOptions struct {
	TargetDir      string
	ProjectSlug    string
	ProjectName    string
	Remote         string
	Entry          string
	Label          string
	Changelog      string
	AccessMode     domain.AccessMode
	Password       string
	TTL            string
	SkipBuild      bool
	ForceArchive   bool
	Strict         bool
	BlockOnSecrets bool
	NoWriteConfig  bool
	Concurrency    int
	OnProgress     func(PublishProgress)
}

// PublishProgress reports stage-level publish progress to CLI, locald SSE, or MCP callers.
type PublishProgress struct {
	Stage         string `json:"stage"` // scan | preflight | plan | upload | commit | done
	Completed     int    `json:"completed"`
	Total         int    `json:"total"`
	UploadedBytes int64  `json:"uploaded_bytes"`
	TotalBytes    int64  `json:"total_bytes"`
	CurrentFile   string `json:"current_file,omitempty"`
}

// PublishReceipt is the structured receipt returned upon successful publication.
type PublishReceipt struct {
	ProjectID      string             `json:"project_id"`
	ProjectSlug    string             `json:"project_slug"`
	VersionID      string             `json:"version_id"`
	VersionNum     int                `json:"version_num"`
	LatestURL      string             `json:"latest_url"`
	VersionURL     string             `json:"version_url"`
	SandboxURL     string             `json:"sandbox_url"`
	AccessMode     string             `json:"access_mode"`
	ExpiresAt      *time.Time         `json:"expires_at,omitempty"`
	ManifestSHA256 string             `json:"manifest_sha256,omitempty"`
	UploadedBlobs  int                `json:"uploaded_blobs"`
	ReusedBlobs    int                `json:"reused_blobs"`
	TotalBytes     int64              `json:"total_bytes"`
	Warnings       []PreflightWarning `json:"warnings,omitempty"`
}

// PublishPlanner prepares a publish plan (detect, scan, preflight, remote plan).
type PublishPlanner interface {
	Plan(ctx context.Context, opts PublishOptions) (*PublishPlan, error)
}

// Publisher orchestrates the complete one-click publish state machine.
type Publisher interface {
	Publish(ctx context.Context, opts PublishOptions) (*PublishReceipt, error)
}

// Engine implements both PublishPlanner and Publisher.
type Engine struct {
	DevSiteDir    string
	Client        *Client // Optional pre-configured client (bypasses ResolveRemote when set)
	ClientFactory func(baseURL, token string) *Client
	BuildRunner   func(ctx context.Context, dir, buildCmd string) error
}

// EngineOption configures an Engine.
type EngineOption func(*Engine)

// WithDevSiteDir overrides the ~/.devsite directory used to load credentials.json.
func WithDevSiteDir(dir string) EngineOption {
	return func(e *Engine) {
		e.DevSiteDir = dir
	}
}

// WithClient injects a pre-configured *Client (ideal for tests or custom transports).
func WithClient(c *Client) EngineOption {
	return func(e *Engine) {
		e.Client = c
	}
}

// WithClientFactory overrides how Engine constructs a *Client from resolved remote credentials.
func WithClientFactory(fn func(baseURL, token string) *Client) EngineOption {
	return func(e *Engine) {
		e.ClientFactory = fn
	}
}

// WithBuildRunner overrides how optional workspace buildCmd commands are executed.
func WithBuildRunner(fn func(ctx context.Context, dir, buildCmd string) error) EngineOption {
	return func(e *Engine) {
		e.BuildRunner = fn
	}
}

// NewEngine creates a new one-click publishing engine.
func NewEngine(opts ...EngineOption) *Engine {
	e := &Engine{
		ClientFactory: func(baseURL, token string) *Client {
			return NewClient(baseURL, token)
		},
		BuildRunner: runShellCommand,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(e)
		}
	}
	return e
}

// Compile-time interface assertions.
var (
	_ PublishPlanner = (*Engine)(nil)
	_ Publisher      = (*Engine)(nil)
)

type preparedPublish struct {
	workspaceDir   string
	targetIsFile   bool
	wsCfg          *config.WorkspaceConfig
	remoteName     string
	remoteURL      string
	client         *Client
	projectSlug    string
	projectName    string
	accessMode     domain.AccessMode
	ttl            string
	detect         *DetectResult
	scan           *ScanResult
	warnings       []PreflightWarning
}

// Plan runs detect -> scan -> preflight -> remote POST /api/v1/publish/plan without uploading blobs.
func (e *Engine) Plan(ctx context.Context, opts PublishOptions) (*PublishPlan, error) {
	prep, err := e.prepare(ctx, opts)
	if err != nil {
		return nil, err
	}
	planResp, err := e.requestPlan(ctx, prep, opts.OnProgress)
	if err != nil {
		return nil, err
	}
	return buildPublishPlan(prep, planResp), nil
}

// Publish orchestrates the complete state machine:
// LoadConfig -> ResolveAuth -> OptionalBuild -> Detect & Scan -> Preflight -> Plan -> Upload -> Commit -> Write .devsite.json.
func (e *Engine) Publish(ctx context.Context, opts PublishOptions) (*PublishReceipt, error) {
	prep, err := e.prepare(ctx, opts)
	if err != nil {
		return nil, err
	}

	var (
		commitResp    *CommitPublishResponse
		uploadedBlobs int
		reusedBlobs   int
	)

	if opts.ForceArchive {
		emitStage(opts.OnProgress, "upload", 0, 1, 0, prep.scan.TotalBytes, "")
		meta := ArchivePublishMeta{
			ProjectSlug: prep.projectSlug,
			ProjectName: prep.projectName,
			EntryPath:   prep.detect.EntryPath,
			Label:       opts.Label,
			Changelog:   opts.Changelog,
			AccessMode:  prep.accessMode,
			Password:    opts.Password,
			TTL:         prep.ttl,
		}
		commitResp, err = PublishArchive(ctx, prep.client, prep.scan.Files, meta)
		if err != nil {
			return nil, err
		}
		uploadedBlobs = len(prep.scan.Files)
		emitStage(opts.OnProgress, "upload", 1, 1, prep.scan.TotalBytes, prep.scan.TotalBytes, "")
	} else {
		// Two-phase CAS publish with 1 automatic session-expiry recovery (410 ERR_PUBLISH_SESSION_EXPIRED).
		for sessionAttempt := 0; sessionAttempt < 2; sessionAttempt++ {
			planResp, err := e.requestPlan(ctx, prep, opts.OnProgress)
			if err != nil {
				return nil, err
			}
			reusedBlobs = planResp.ReusedBlobs

			if len(planResp.MissingBlobs) > 0 {
				stats, err := UploadMissingBlobs(ctx, prep.client, planResp.UploadSessionID, planResp.MissingBlobs, prep.scan.Files, UploadOptions{
					Concurrency: opts.Concurrency,
					OnProgress:  opts.OnProgress,
				})
				if err != nil {
					return nil, err
				}
				uploadedBlobs += stats.UploadedCount
			}

			emitStage(opts.OnProgress, "commit", 0, 1, prep.scan.TotalBytes, prep.scan.TotalBytes, "")
			commitReq := CommitPublishRequest{
				UploadSessionID: planResp.UploadSessionID,
				Label:           opts.Label,
				Changelog:       opts.Changelog,
				Activate:        true,
				AccessMode:      prep.accessMode,
				Password:        opts.Password,
				TTL:             prep.ttl,
			}
			commitResp, err = prep.client.CommitPublish(ctx, commitReq)
			if err != nil {
				if sessionAttempt == 0 && domain.IsCode(err, domain.ErrPublishSessionExpired) {
					continue
				}
				return nil, err
			}
			break
		}
	}

	if commitResp == nil {
		return nil, domain.NewError(domain.ErrInternal, "publish did not produce a commit response")
	}

	// Write non-sensitive metadata back to .devsite.json (NEVER writes tokens or passwords).
	if !opts.NoWriteConfig && !prep.targetIsFile {
		e.writeBackWorkspaceConfig(prep, commitResp.ProjectSlug)
	}

	emitStage(opts.OnProgress, "done", 1, 1, prep.scan.TotalBytes, prep.scan.TotalBytes, "")

	receipt := &PublishReceipt{
		ProjectID:      commitResp.ProjectID,
		ProjectSlug:    commitResp.ProjectSlug,
		VersionID:      commitResp.VersionID,
		VersionNum:     commitResp.VersionNum,
		LatestURL:      commitResp.URLs.Latest,
		VersionURL:     commitResp.URLs.Version,
		SandboxURL:     commitResp.URLs.Sandbox,
		AccessMode:     commitResp.AccessMode,
		ExpiresAt:      commitResp.ExpiresAt,
		ManifestSHA256: commitResp.ManifestSHA256,
		UploadedBlobs:  uploadedBlobs,
		ReusedBlobs:    reusedBlobs,
		TotalBytes:     commitResp.TotalBytes,
		Warnings:       prep.warnings,
	}
	if receipt.ManifestSHA256 == "" {
		receipt.ManifestSHA256 = prep.scan.ManifestSHA256
	}
	if receipt.TotalBytes == 0 {
		receipt.TotalBytes = prep.scan.TotalBytes
	}
	return receipt, nil
}

func (e *Engine) prepare(ctx context.Context, opts PublishOptions) (*preparedPublish, error) {
	target := strings.TrimSpace(opts.TargetDir)
	if target == "" {
		target = "."
	}
	absTarget, err := filepath.Abs(target)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInvalidPath, "failed to resolve target path", err)
	}

	info, err := os.Lstat(absTarget)
	if err != nil {
		return nil, domain.WrapError(domain.ErrInvalidPath, fmt.Sprintf("target path not found: %s", target), err)
	}

	targetIsFile := !info.IsDir()
	workspaceDir := absTarget
	if targetIsFile {
		workspaceDir = filepath.Dir(absTarget)
	}

	// 1. Load .devsite.json if present (collect forbidden-key warnings).
	wsCfg, cfgWarnings, err := config.LoadWorkspaceConfigOptional(workspaceDir)
	if err != nil {
		return nil, err
	}

	var warnings []PreflightWarning
	for _, w := range cfgWarnings {
		warnings = append(warnings, PreflightWarning{
			Code:    "WARN_WORKSPACE_SECRET_KEY",
			Level:   "warn",
			Path:    config.WorkspaceFileName,
			Message: w,
		})
	}

	// 2. Resolve remote & auth.
	preferredRemote := strings.TrimSpace(opts.Remote)
	if preferredRemote == "" && wsCfg != nil {
		preferredRemote = strings.TrimSpace(wsCfg.Remote)
	}

	var (
		client     *Client
		remoteName string
		remoteURL  string
	)
	if e.Client != nil {
		client = e.Client
		remoteURL = e.Client.BaseURL
		remoteName = preferredRemote
	} else {
		resolved, credWarnings, err := config.ResolveRemote(e.DevSiteDir, preferredRemote)
		if err != nil {
			return nil, err
		}
		for _, w := range credWarnings {
			warnings = append(warnings, PreflightWarning{
				Code:    "WARN_CREDENTIALS_PERM",
				Level:   "warn",
				Message: w,
			})
		}
		remoteName = resolved.Name
		remoteURL = resolved.BaseURL
		factory := e.ClientFactory
		if factory == nil {
			factory = func(baseURL, token string) *Client { return NewClient(baseURL, token) }
		}
		client = factory(resolved.BaseURL, resolved.Token)
	}

	// 3. Optional buildCmd execution.
	if !targetIsFile && !opts.SkipBuild && wsCfg != nil && strings.TrimSpace(wsCfg.BuildCmd) != "" {
		runner := e.BuildRunner
		if runner == nil {
			runner = runShellCommand
		}
		if err := runner(ctx, workspaceDir, wsCfg.BuildCmd); err != nil {
			return nil, domain.WrapError(domain.ErrPreflightBlocked, "workspace buildCmd failed", err)
		}
	}

	// 4. Prototype detection.
	emitStage(opts.OnProgress, "scan", 0, 0, 0, 0, "")
	detectRes, err := DetectPrototype(absTarget, wsCfg, opts.Entry)
	if err != nil {
		return nil, err
	}
	warnings = append(warnings, detectRes.Warnings...)

	// 5. Workspace scan.
	var ignorePatterns []string
	if wsCfg != nil && len(wsCfg.Ignore) > 0 {
		ignorePatterns = append(ignorePatterns, wsCfg.Ignore...)
	}
	scanRes, err := Scan(ctx, ScanOptions{
		RootDir:        detectRes.RootDir,
		SingleFilePath: detectRes.SingleFile,
		IgnorePatterns: ignorePatterns,
	})
	if err != nil {
		return nil, err
	}
	emitStage(opts.OnProgress, "scan", len(scanRes.Files), len(scanRes.Files), 0, scanRes.TotalBytes, "")

	// 6. Offline preflight check.
	emitStage(opts.OnProgress, "preflight", 0, 1, 0, scanRes.TotalBytes, "")
	pfRes, err := RunPreflight(ctx, scanRes, PreflightOptions{
		EntryPath:      detectRes.EntryPath,
		Strict:         opts.Strict,
		BlockOnSecrets: opts.BlockOnSecrets,
	})
	if pfRes != nil {
		warnings = append(warnings, pfRes.Warnings...)
	}
	if err != nil {
		return nil, err
	}
	emitStage(opts.OnProgress, "preflight", 1, 1, 0, scanRes.TotalBytes, "")

	// 7. Merge project slug, name, access mode, TTL.
	slug := strings.TrimSpace(opts.ProjectSlug)
	if slug == "" && wsCfg != nil {
		slug = strings.TrimSpace(wsCfg.ProjectSlug)
	}
	if slug == "" {
		baseName := filepath.Base(workspaceDir)
		if targetIsFile {
			baseName = strings.TrimSuffix(filepath.Base(absTarget), filepath.Ext(absTarget))
		}
		slug = deriveSlug(baseName)
	}
	if err := domain.ValidateSlug(slug); err != nil {
		return nil, err
	}

	projName := strings.TrimSpace(opts.ProjectName)
	if projName == "" {
		projName = slug
	}

	accessMode := opts.AccessMode
	if accessMode == "" && wsCfg != nil {
		accessMode = wsCfg.DefaultAccess
	}
	if accessMode != "" {
		if err := domain.ValidateAccessMode(accessMode); err != nil {
			return nil, err
		}
	}

	ttl := strings.TrimSpace(opts.TTL)
	if ttl == "" && wsCfg != nil {
		ttl = strings.TrimSpace(wsCfg.DefaultTTL)
	}

	return &preparedPublish{
		workspaceDir: workspaceDir,
		targetIsFile: targetIsFile,
		wsCfg:        wsCfg,
		remoteName:   remoteName,
		remoteURL:    remoteURL,
		client:       client,
		projectSlug:  slug,
		projectName:  projName,
		accessMode:   accessMode,
		ttl:          ttl,
		detect:       detectRes,
		scan:         scanRes,
		warnings:     warnings,
	}, nil
}

func (e *Engine) requestPlan(ctx context.Context, prep *preparedPublish, onProgress func(PublishProgress)) (*PlanPublishResponse, error) {
	emitStage(onProgress, "plan", 0, 1, 0, prep.scan.TotalBytes, "")
	planFiles := make([]PlanFileEntry, len(prep.scan.Files))
	for i, f := range prep.scan.Files {
		planFiles[i] = PlanFileEntry{
			RelPath:     f.RelPath,
			SHA256:      f.SHA256,
			SizeBytes:   f.SizeBytes,
			ContentType: f.ContentType,
		}
	}
	resp, err := prep.client.PlanPublish(ctx, PlanPublishRequest{
		ProjectSlug: prep.projectSlug,
		ProjectName: prep.projectName,
		AutoCreate:  true,
		SourceType:  prep.detect.SourceType,
		EntryPath:   prep.detect.EntryPath,
		Files:       planFiles,
	})
	if err != nil {
		return nil, err
	}
	emitStage(onProgress, "plan", 1, 1, 0, prep.scan.TotalBytes, "")
	return resp, nil
}

func buildPublishPlan(prep *preparedPublish, planResp *PlanPublishResponse) *PublishPlan {
	missingSet := make(map[string]struct{}, len(planResp.MissingBlobs))
	for _, h := range planResp.MissingBlobs {
		missingSet[h] = struct{}{}
	}
	var uploadBytes int64
	counted := make(map[string]struct{}, len(planResp.MissingBlobs))
	for _, f := range prep.scan.Files {
		if _, need := missingSet[f.SHA256]; need {
			if _, done := counted[f.SHA256]; !done {
				counted[f.SHA256] = struct{}{}
				uploadBytes += f.SizeBytes
			}
		}
	}
	return &PublishPlan{
		UploadSessionID: planResp.UploadSessionID,
		ProjectSlug:     prep.projectSlug,
		SourceType:      prep.detect.SourceType,
		EntryPath:       prep.detect.EntryPath,
		Files:           prep.scan.Files,
		MissingBlobs:    planResp.MissingBlobs,
		ReusedBlobs:     planResp.ReusedBlobs,
		UploadBytes:     uploadBytes,
		TotalBytes:      prep.scan.TotalBytes,
		ManifestSHA256:  prep.scan.ManifestSHA256,
		Warnings:        prep.warnings,
	}
}

func (e *Engine) writeBackWorkspaceConfig(prep *preparedPublish, resolvedSlug string) {
	cfg := &config.WorkspaceConfig{}
	if prep.wsCfg != nil {
		*cfg = *prep.wsCfg
	}
	if resolvedSlug != "" {
		cfg.ProjectSlug = resolvedSlug
	} else {
		cfg.ProjectSlug = prep.projectSlug
	}
	if cfg.Remote == "" {
		if prep.remoteName != "" {
			cfg.Remote = prep.remoteName
		} else if prep.remoteURL != "" {
			cfg.Remote = prep.remoteURL
		}
	}
	if cfg.RootDir == "" {
		if rel, err := filepath.Rel(prep.workspaceDir, prep.detect.RootDir); err == nil {
			rel = filepath.ToSlash(rel)
			if rel == "" {
				rel = "."
			}
			cfg.RootDir = rel
		} else {
			cfg.RootDir = "."
		}
	}
	if cfg.Entry == "" {
		cfg.Entry = prep.detect.EntryPath
	}
	if cfg.DefaultAccess == "" && prep.accessMode != "" {
		cfg.DefaultAccess = prep.accessMode
	}
	if cfg.DefaultTTL == "" && prep.ttl != "" {
		cfg.DefaultTTL = prep.ttl
	}
	// Best-effort write-back; non-fatal if directory is read-only.
	_ = config.SaveWorkspaceConfig(prep.workspaceDir, cfg)
}

func emitStage(cb func(PublishProgress), stage string, completed, total int, uploadedBytes, totalBytes int64, currentFile string) {
	if cb == nil {
		return
	}
	cb(PublishProgress{
		Stage:         stage,
		Completed:     completed,
		Total:         total,
		UploadedBytes: uploadedBytes,
		TotalBytes:    totalBytes,
		CurrentFile:   currentFile,
	})
}

var (
	reNonSlugChars = regexp.MustCompile(`[^a-z0-9-]+`)
	reMultiHyphen  = regexp.MustCompile(`-{2,}`)
)

func deriveSlug(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = reNonSlugChars.ReplaceAllString(s, "-")
	s = reMultiHyphen.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 64 {
		s = strings.TrimRight(s[:64], "-")
	}
	if len(s) < 3 {
		s = fmt.Sprintf("proto-%s", s)
		s = strings.TrimRight(s, "-")
		for len(s) < 3 {
			s += "0"
		}
	}
	if err := domain.ValidateSlug(s); err != nil {
		return "devsite-proto"
	}
	return s
}

func runShellCommand(ctx context.Context, dir, buildCmd string) error {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/C", buildCmd)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", buildCmd)
	}
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
