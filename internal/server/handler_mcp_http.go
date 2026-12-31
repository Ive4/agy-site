package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/devsite/devsite/internal/auth"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/idgen"
	"github.com/devsite/devsite/internal/store"
	"github.com/devsite/devsite/internal/viewer"
	"github.com/devsite/devsite/internal/webhook"
)

type jsonRPCRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type jsonRPCResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *jsonRPCError   `json:"error,omitempty"`
}

type jsonRPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpToolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type mcpCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

func (s *Server) handleMCPHTTPGet(w http.ResponseWriter, r *http.Request) {
	if _, err := s.authenticate(r); err != nil {
		writeError(w, r, err)
		return
	}
	w.Header().Set("Allow", "POST")
	writeJSON(w, http.StatusMethodNotAllowed, map[string]any{
		"name":      "devsite-remote-mcp",
		"version":   "2.0.0",
		"transport": "streamable-http",
		"message":   "Use HTTP POST with JSON-RPC 2.0 payloads.",
	})
}

func (s *Server) handleMCPHTTP(w http.ResponseWriter, r *http.Request) {
	p, err := s.authenticate(r)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if p.IsAdminSession {
		if csrfErr := s.verifyCSRF(r); csrfErr != nil {
			writeError(w, r, csrfErr)
			return
		}
	}

	var req jsonRPCRequest
	if err := decodeJSON(r, &req, 2*1024*1024); err != nil {
		writeJSON(w, http.StatusBadRequest, jsonRPCResponse{
			JSONRPC: "2.0",
			Error:   &jsonRPCError{Code: -32700, Message: "invalid JSON-RPC request"},
		})
		return
	}
	if req.JSONRPC != "2.0" || strings.TrimSpace(req.Method) == "" {
		writeJSON(w, http.StatusBadRequest, jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &jsonRPCError{Code: -32600, Message: "jsonrpc must be '2.0' and method is required"},
		})
		return
	}

	switch req.Method {
	case "initialize":
		protoVer := "2025-03-26"
		var initParams struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(req.Params) > 0 && json.Unmarshal(req.Params, &initParams) == nil && initParams.ProtocolVersion != "" {
			protoVer = initParams.ProtocolVersion
		}
		writeJSON(w, http.StatusOK, jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": protoVer,
				"capabilities": map[string]any{
					"tools": map[string]any{},
				},
				"serverInfo": map[string]any{
					"name":    "devsite-remote-mcp",
					"version": "2.0.0",
				},
			},
		})

	case "notifications/initialized":
		w.WriteHeader(http.StatusAccepted)

	case "ping":
		writeJSON(w, http.StatusOK, jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{},
		})

	case "tools/list":
		writeJSON(w, http.StatusOK, jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"tools": remoteMCPTools(),
			},
		})

	case "tools/call":
		var params mcpCallParams
		if err := json.Unmarshal(req.Params, &params); err != nil || strings.TrimSpace(params.Name) == "" {
			writeJSON(w, http.StatusOK, jsonRPCResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &jsonRPCError{Code: -32602, Message: "invalid tools/call params"},
			})
			return
		}
		text, isErr := s.callRemoteMCPTool(r.Context(), p, params.Name, params.Arguments)
		writeJSON(w, http.StatusOK, jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content": []map[string]any{
					{"type": "text", "text": text},
				},
				"isError": isErr,
			},
		})

	default:
		writeJSON(w, http.StatusOK, jsonRPCResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &jsonRPCError{Code: -32601, Message: "method not found: " + req.Method},
		})
	}
}

func remoteMCPTools() []mcpToolDef {
	return []mcpToolDef{
		{
			Name:        "devsite_list",
			Description: "List DevSite prototype projects with optional search, folder, tag, and demand_status filters.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":         map[string]any{"type": "string"},
					"folder":        map[string]any{"type": "string"},
					"tag":           map[string]any{"type": "string"},
					"demand_status": map[string]any{"type": "string", "enum": []string{"draft", "review", "approved", "archived"}},
					"limit":         map[string]any{"type": "integer"},
				},
			},
		},
		{
			Name:        "devsite_get_info",
			Description: "Get metadata, versions, page sitemap, and design tokens for a prototype project.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"project"},
				"properties": map[string]any{
					"project": map[string]any{"type": "string"},
					"version": map[string]any{"type": "integer"},
				},
			},
		},
		{
			Name:        "devsite_get_spec",
			Description: "Compile and return the product specification brief (PRD, page specs, shipped docs, and numbered spec annotations) in markdown or json.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"project"},
				"properties": map[string]any{
					"project": map[string]any{"type": "string"},
					"version": map[string]any{"type": "integer"},
					"format":  map[string]any{"type": "string", "enum": []string{"markdown", "json"}},
				},
			},
		},
		{
			Name:        "devsite_read_page",
			Description: "Inspect an HTML page structure (title, headings, links, forms, buttons, text summary, design tokens) for a project version.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"project"},
				"properties": map[string]any{
					"project":        map[string]any{"type": "string"},
					"path":           map[string]any{"type": "string"},
					"version":        map[string]any{"type": "integer"},
					"include_source": map[string]any{"type": "boolean"},
				},
			},
		},
		{
			Name:        "devsite_diff_versions",
			Description: "Diff two prototype versions, returning file changes, bounded unified diffs, and annotation deltas.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"project"},
				"properties": map[string]any{
					"project": map[string]any{"type": "string"},
					"from":    map[string]any{"type": "integer"},
					"to":      map[string]any{"type": "integer"},
				},
			},
		},
		{
			Name:        "devsite_list_comments",
			Description: "List spec annotations and review discussions for a prototype project.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"project"},
				"properties": map[string]any{
					"project":           map[string]any{"type": "string"},
					"version":           map[string]any{"type": "integer"},
					"page_path":         map[string]any{"type": "string"},
					"kind":              map[string]any{"type": "string", "enum": []string{"spec", "review", "all"}},
					"category":          map[string]any{"type": "string"},
					"status":            map[string]any{"type": "string", "enum": []string{"open", "resolved", "all"}},
					"include_inherited": map[string]any{"type": "boolean"},
				},
			},
		},
		{
			Name:        "devsite_annotate",
			Description: "Create, reply to, or update a spec or review annotation on a prototype project.",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"project"},
				"properties": map[string]any{
					"project":      map[string]any{"type": "string"},
					"comment_id":   map[string]any{"type": "string", "description": "If set, updates this existing comment."},
					"parent_id":    map[string]any{"type": "string", "description": "If set, posts a threaded reply."},
					"version":      map[string]any{"type": "integer"},
					"page_path":    map[string]any{"type": "string"},
					"kind":         map[string]any{"type": "string", "enum": []string{"spec", "review"}},
					"category":     map[string]any{"type": "string"},
					"body":         map[string]any{"type": "string"},
					"author_name":  map[string]any{"type": "string"},
					"anchor_label": map[string]any{"type": "string"},
					"anchor_x":     map[string]any{"type": "number"},
					"anchor_y":     map[string]any{"type": "number"},
					"anchor_w":     map[string]any{"type": "number"},
					"anchor_h":     map[string]any{"type": "number"},
					"persistent":   map[string]any{"type": "boolean"},
					"resolved":     map[string]any{"type": "boolean"},
				},
			},
		},
		{
			Name:        "devsite_update_demand_status",
			Description: "Update a prototype project's demand_status (draft, review, approved, archived).",
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"project", "demand_status"},
				"properties": map[string]any{
					"project":       map[string]any{"type": "string"},
					"demand_status": map[string]any{"type": "string", "enum": []string{"draft", "review", "approved", "archived"}},
				},
			},
		},
	}
}

func (s *Server) callRemoteMCPTool(ctx context.Context, p *principal, name string, rawArgs json.RawMessage) (string, bool) {
	if len(rawArgs) == 0 {
		rawArgs = json.RawMessage("{}")
	}

	switch name {
	case "devsite_list":
		if !auth.HasScope(p.Scopes, domain.ScopeRead) {
			return "forbidden: missing read scope", true
		}
		var args struct {
			Query        string              `json:"query"`
			Folder       string              `json:"folder"`
			Tag          string              `json:"tag"`
			DemandStatus domain.DemandStatus `json:"demand_status"`
			Limit        int                 `json:"limit"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return "invalid arguments: " + err.Error(), true
		}
		if args.DemandStatus != "" {
			if err := domain.ValidateDemandStatus(args.DemandStatus); err != nil {
				return err.Error(), true
			}
		}
		if args.Limit <= 0 || args.Limit > 100 {
			args.Limit = 20
		}
		projects, total, err := s.store.ListProjects(ctx, store.ListProjectsFilter{
			Query: args.Query, Folder: args.Folder, Tag: args.Tag,
			DemandStatus: args.DemandStatus, Limit: args.Limit,
		})
		if err != nil {
			return err.Error(), true
		}
		folders, tags, _ := s.store.ListProjectFacets(ctx)
		dtos := make([]projectDTO, 0, len(projects))
		for i := range projects {
			dtos = append(dtos, s.buildProjectDTO(ctx, &projects[i], false))
		}
		return marshalMCPJSON(map[string]any{
			"items": dtos, "total": total, "folders": folders, "tags": tags,
		})

	case "devsite_get_info":
		if !auth.HasScope(p.Scopes, domain.ScopeRead) {
			return "forbidden: missing read scope", true
		}
		var args struct {
			Project string `json:"project"`
			Version int    `json:"version"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return "invalid arguments: " + err.Error(), true
		}
		proj, err := s.resolveProject(ctx, args.Project)
		if err != nil {
			return err.Error(), true
		}
		versions, _ := s.store.ListVersions(ctx, proj.ID)
		verStr := ""
		if args.Version > 0 {
			verStr = strconv.Itoa(args.Version)
		}
		ver, verErr := s.resolveTargetVersion(ctx, proj, verStr)
		out := map[string]any{
			"project":  s.buildProjectDTO(ctx, proj, true),
			"versions": versions,
		}
		if verErr == nil && ver != nil {
			if files, err := s.store.ListVersionFiles(ctx, ver.ID); err == nil {
				pageSpecs, _ := s.store.ListPageSpecs(ctx, proj.ID)
				if sm, err := s.buildSiteMapForVersion(ctx, ver, files, pageSpecs); err == nil {
					out["sitemap"] = sm
				}
			}
		}
		return marshalMCPJSON(out)

	case "devsite_get_spec":
		if !auth.HasScope(p.Scopes, domain.ScopeRead) {
			return "forbidden: missing read scope", true
		}
		var args struct {
			Project string `json:"project"`
			Version int    `json:"version"`
			Format  string `json:"format"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return "invalid arguments: " + err.Error(), true
		}
		proj, err := s.resolveProject(ctx, args.Project)
		if err != nil {
			return err.Error(), true
		}
		verStr := ""
		if args.Version > 0 {
			verStr = strconv.Itoa(args.Version)
		}
		ver, err := s.resolveTargetVersion(ctx, proj, verStr)
		if err != nil {
			return err.Error(), true
		}
		brief, err := s.compileProjectSpecBrief(ctx, proj, ver)
		if err != nil {
			return err.Error(), true
		}
		if strings.EqualFold(args.Format, "json") {
			return marshalMCPJSON(brief)
		}
		return brief.Markdown, false

	case "devsite_read_page":
		if !auth.HasScope(p.Scopes, domain.ScopeRead) {
			return "forbidden: missing read scope", true
		}
		var args struct {
			Project       string `json:"project"`
			Path          string `json:"path"`
			Version       int    `json:"version"`
			IncludeSource *bool  `json:"include_source"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return "invalid arguments: " + err.Error(), true
		}
		proj, err := s.resolveProject(ctx, args.Project)
		if err != nil {
			return err.Error(), true
		}
		verStr := ""
		if args.Version > 0 {
			verStr = strconv.Itoa(args.Version)
		}
		ver, err := s.resolveTargetVersion(ctx, proj, verStr)
		if err != nil {
			return err.Error(), true
		}
		includeSrc := false
		if args.IncludeSource != nil {
			includeSrc = *args.IncludeSource
		}
		insp, err := s.inspectVersionPage(ctx, ver, args.Path, includeSrc)
		if err != nil {
			return err.Error(), true
		}
		return marshalMCPJSON(insp)

	case "devsite_diff_versions":
		if !auth.HasScope(p.Scopes, domain.ScopeRead) {
			return "forbidden: missing read scope", true
		}
		var args struct {
			Project string `json:"project"`
			From    int    `json:"from"`
			To      int    `json:"to"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return "invalid arguments: " + err.Error(), true
		}
		proj, err := s.resolveProject(ctx, args.Project)
		if err != nil {
			return err.Error(), true
		}
		toStr := ""
		if args.To > 0 {
			toStr = strconv.Itoa(args.To)
		}
		toVer, err := s.resolveTargetVersion(ctx, proj, toStr)
		if err != nil {
			return err.Error(), true
		}
		fromNum := args.From
		if fromNum <= 0 {
			fromNum = toVer.VersionNum - 1
		}
		if fromNum <= 0 {
			return marshalMCPJSON(map[string]any{
				"from_version": 0, "to_version": toVer.VersionNum,
				"summary": map[string]int{"added": 0, "modified": 0, "removed": 0, "unchanged": 0},
				"files":   []any{},
			})
		}
		diff, err := s.computeVersionDiff(ctx, proj, fromNum, toVer)
		if err != nil {
			return err.Error(), true
		}
		return marshalMCPJSON(diff)

	case "devsite_list_comments":
		if !auth.HasScope(p.Scopes, domain.ScopeRead) {
			return "forbidden: missing read scope", true
		}
		var args struct {
			Project          string `json:"project"`
			Version          int    `json:"version"`
			PagePath         string `json:"page_path"`
			Kind             string `json:"kind"`
			Category         string `json:"category"`
			Status           string `json:"status"`
			IncludeInherited *bool  `json:"include_inherited"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return "invalid arguments: " + err.Error(), true
		}
		proj, err := s.resolveProject(ctx, args.Project)
		if err != nil {
			return err.Error(), true
		}
		var verID string
		if args.Version > 0 {
			ver, err := s.store.GetVersionByNum(ctx, proj.ID, args.Version)
			if err != nil {
				return err.Error(), true
			}
			verID = ver.ID
		}
		inc := true
		if args.IncludeInherited != nil {
			inc = *args.IncludeInherited
		}
		f := store.ListCommentsFilter{
			VersionID: verID, PagePath: strings.TrimSpace(args.PagePath),
			IncludeInherited: inc, Limit: 200,
		}
		if args.Kind != "" && args.Kind != "all" {
			f.Kind = domain.CommentKind(args.Kind)
			if err := domain.ValidateCommentKind(f.Kind); err != nil {
				return err.Error(), true
			}
		}
		if args.Category != "" && args.Category != "all" {
			f.Category = domain.CommentCategory(args.Category)
			if err := domain.ValidateCommentCategory(f.Category); err != nil {
				return err.Error(), true
			}
		}
		switch args.Status {
		case "open":
			b := false
			f.Resolved = &b
		case "resolved":
			b := true
			f.Resolved = &b
		}
		items, total, err := s.store.ListComments(ctx, proj.ID, f)
		if err != nil {
			return err.Error(), true
		}
		return marshalMCPJSON(map[string]any{"items": items, "total": total})

	case "devsite_annotate":
		if !auth.HasAnyScope(p.Scopes, domain.ScopeComment, domain.ScopePublish, domain.ScopeAdmin) {
			return "forbidden: missing comment or publish scope", true
		}
		var args struct {
			Project     string                 `json:"project"`
			CommentID   string                 `json:"comment_id"`
			ParentID    *string                `json:"parent_id"`
			Version     int                    `json:"version"`
			PagePath    string                 `json:"page_path"`
			Kind        domain.CommentKind     `json:"kind"`
			Category    domain.CommentCategory `json:"category"`
			Body        *string                `json:"body"`
			AuthorName  string                 `json:"author_name"`
			AnchorLabel *string                `json:"anchor_label"`
			AnchorX     *float64               `json:"anchor_x"`
			AnchorY     *float64               `json:"anchor_y"`
			AnchorW     *float64               `json:"anchor_w"`
			AnchorH     *float64               `json:"anchor_h"`
			Persistent  *bool                  `json:"persistent"`
			Resolved    *bool                  `json:"resolved"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return "invalid arguments: " + err.Error(), true
		}
		proj, err := s.resolveProject(ctx, args.Project)
		if err != nil {
			return err.Error(), true
		}

		// Update path
		if cid := strings.TrimSpace(args.CommentID); cid != "" {
			cmt, err := s.store.GetCommentByID(ctx, cid)
			if err != nil || cmt.ProjectID != proj.ID {
				return "comment not found for project", true
			}
			if args.Body != nil {
				cmt.Body = strings.TrimSpace(*args.Body)
			}
			if args.Category != "" {
				if err := domain.ValidateCommentCategory(args.Category); err != nil {
					return err.Error(), true
				}
				cmt.Category = args.Category
			}
			if args.AnchorLabel != nil {
				cmt.AnchorLabel = strings.TrimSpace(*args.AnchorLabel)
			}
			if args.AnchorX != nil {
				cmt.AnchorX = args.AnchorX
			}
			if args.AnchorY != nil {
				cmt.AnchorY = args.AnchorY
			}
			if args.AnchorW != nil {
				cmt.AnchorW = args.AnchorW
			}
			if args.AnchorH != nil {
				cmt.AnchorH = args.AnchorH
			}
			if args.Persistent != nil {
				cmt.Persistent = *args.Persistent
			}
			if args.Resolved != nil {
				cmt.Resolved = *args.Resolved
			}
			if err := domain.ValidateComment(cmt.AuthorName, cmt.Body, cmt.AnchorX, cmt.AnchorY); err != nil {
				return err.Error(), true
			}
			if err := s.store.UpdateComment(ctx, cmt); err != nil {
				return err.Error(), true
			}
			return marshalMCPJSON(cmt)
		}

		// Create / reply path
		if args.Body == nil || strings.TrimSpace(*args.Body) == "" {
			return "body is required when creating a comment", true
		}
		kind := args.Kind
		if kind == "" {
			kind = domain.CommentKindReview
		}
		if err := domain.ValidateCommentKind(kind); err != nil {
			return err.Error(), true
		}
		cat := args.Category
		if cat == "" {
			cat = domain.CommentCategoryGeneral
		}
		if err := domain.ValidateCommentCategory(cat); err != nil {
			return err.Error(), true
		}
		author := strings.TrimSpace(args.AuthorName)
		if author == "" {
			author = "Antigravity AI"
		}
		if err := domain.ValidateComment(author, *args.Body, args.AnchorX, args.AnchorY); err != nil {
			return err.Error(), true
		}
		if err := domain.ValidateCommentBox(args.AnchorX, args.AnchorY, args.AnchorW, args.AnchorH); err != nil {
			return err.Error(), true
		}
		var parentCmt *domain.Comment
		var parentID *string
		if args.ParentID != nil && strings.TrimSpace(*args.ParentID) != "" {
			pid := strings.TrimSpace(*args.ParentID)
			pc, err := s.store.GetCommentByID(ctx, pid)
			if err != nil || pc.ProjectID != proj.ID {
				return "parent comment not found for project", true
			}
			parentCmt = pc
			parentID = &pid
		}
		var ver *domain.Version
		if args.Version > 0 {
			ver, err = s.store.GetVersionByNum(ctx, proj.ID, args.Version)
		} else if parentCmt != nil {
			ver, err = s.store.GetVersionByID(ctx, parentCmt.VersionID)
		} else {
			ver, err = s.resolveTargetVersion(ctx, proj, "")
		}
		if err != nil {
			return err.Error(), true
		}
		pagePath := strings.TrimSpace(args.PagePath)
		if pagePath == "" && parentCmt != nil {
			pagePath = parentCmt.PagePath
		}
		if pagePath == "" {
			pagePath = ver.EntryPath
		}
		persistent := kind == domain.CommentKindSpec
		if args.Persistent != nil {
			persistent = *args.Persistent
		}
		label := ""
		if args.AnchorLabel != nil {
			label = strings.TrimSpace(*args.AnchorLabel)
		}
		now := s.nowFunc().UTC()
		cmt := &domain.Comment{
			ID: idgen.NewID("cmt"), ProjectID: proj.ID, VersionID: ver.ID,
			PagePath: pagePath, Kind: kind, Category: cat, ParentID: parentID,
			AuthorName: author, AuthorRole: domain.AuthorRoleAI, Body: strings.TrimSpace(*args.Body),
			AnchorX: args.AnchorX, AnchorY: args.AnchorY, AnchorW: args.AnchorW, AnchorH: args.AnchorH,
			AnchorLabel: label, Persistent: persistent, CreatedAt: now, UpdatedAt: now,
		}
		if err := s.store.CreateComment(ctx, cmt); err != nil {
			return err.Error(), true
		}
		if s.webhooks != nil {
			s.webhooks.Dispatch(ctx, webhook.EventCommentCreated, webhook.EventPayload{
				ProjectSlug: proj.Slug, ProjectName: proj.Name, DemandStatus: string(proj.DemandStatus),
				VersionNum: ver.VersionNum, PreviewURL: viewer.LatestURL(s.cfg.PublicURL, proj.Slug),
				Actor: p.Actor, Summary: proj.Name + ": new " + string(cmt.Kind) + " comment by " + cmt.AuthorName,
				Detail: cmt.Body, Timestamp: now,
			})
		}
		return marshalMCPJSON(cmt)

	case "devsite_update_demand_status":
		if !auth.HasAnyScope(p.Scopes, domain.ScopePublish, domain.ScopeAdmin) {
			return "forbidden: missing publish or admin scope", true
		}
		var args struct {
			Project      string              `json:"project"`
			DemandStatus domain.DemandStatus `json:"demand_status"`
		}
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return "invalid arguments: " + err.Error(), true
		}
		if err := domain.ValidateDemandStatus(args.DemandStatus); err != nil {
			return err.Error(), true
		}
		proj, err := s.resolveProject(ctx, args.Project)
		if err != nil {
			return err.Error(), true
		}
		prevStatus := proj.DemandStatus
		proj.DemandStatus = args.DemandStatus
		if err := s.store.UpdateProject(ctx, proj); err != nil {
			return err.Error(), true
		}
		s.appendAudit(ctx, s.store, p.Actor, "project.update", "project", proj.ID, map[string]any{
			"slug": proj.Slug, "demand_status": proj.DemandStatus, "via": "mcp_http",
		})
		if prevStatus != proj.DemandStatus && s.webhooks != nil {
			s.webhooks.Dispatch(ctx, webhook.EventStatusChanged, webhook.EventPayload{
				ProjectSlug: proj.Slug, ProjectName: proj.Name, DemandStatus: string(proj.DemandStatus),
				PreviewURL: viewer.LatestURL(s.cfg.PublicURL, proj.Slug),
				Actor:      p.Actor, Summary: proj.Name + " status changed to " + string(proj.DemandStatus),
				Detail:    "Previous status: " + string(prevStatus),
				Timestamp: s.nowFunc().UTC(),
			})
		}
		return marshalMCPJSON(s.buildProjectDTO(ctx, proj, false))

	default:
		return fmt.Sprintf("unknown tool: %s", name), true
	}
}

func marshalMCPJSON(v any) (string, bool) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err.Error(), true
	}
	return string(b), false
}
