package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/publisher"
)

func (s *Server) toolAppState(ctx context.Context, raw json.RawMessage) *CallToolResult {
	var in struct {
		Section     string `json:"section"`
		ProjectSlug string `json:"projectSlug"`
		Cursor      string `json:"cursor"`
		Query       string `json:"query"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &in); err != nil {
			return toolError("ERR_INVALID_REQUEST", "invalid arguments for devsite_app_state: "+err.Error(), false, "")
		}
	}

	section := strings.ToLower(strings.TrimSpace(in.Section))
	if section == "" {
		section = "bootstrap"
	}

	st := s.state.Load()
	wsInfo := s.inspectWorkspace(ctx)

	switch section {
	case "local_workspace":
		return toolOK("local workspace state loaded", map[string]any{
			"workspace":      wsInfo,
			"localWorkspace": wsInfo,
			"uiPrefs":        st.UIPrefs,
		})

	case "bootstrap":
		slug := strings.TrimSpace(in.ProjectSlug)
		if slug == "" {
			if st.UIPrefs.LastProjectSlug != "" {
				slug = st.UIPrefs.LastProjectSlug
			} else if wsSlug, _ := wsInfo["projectSlug"].(string); wsSlug != "" {
				slug = wsSlug
			}
		}
		snapshot := s.buildBootstrapSnapshot(ctx, slug, normalizeTab(st.UIPrefs.ActiveTab), wsInfo, st)
		return toolOK("bootstrap state loaded", snapshot)

	case "projects":
		client, resolved, err := s.resolveRemoteClient("")
		if err != nil {
			return toolOK("unauthenticated", s.unauthenticatedSnapshot(wsInfo, st, err))
		}
		offset := 0
		if v, err := strconv.Atoi(strings.TrimSpace(in.Cursor)); err == nil && v >= 0 {
			offset = v
		}
		resp, err := client.ListProjects(ctx, strings.TrimSpace(in.Query), 30, offset)
		if err != nil {
			return s.toolErrorFromErr(err)
		}
		projects := make([]map[string]any, 0, len(resp.Items))
		for _, p := range resp.Items {
			projects = append(projects, formatProjectSummary(resolved.BaseURL, p))
		}
		nextCursor := ""
		if offset+len(resp.Items) < resp.Total {
			nextCursor = strconv.Itoa(offset + len(resp.Items))
		}
		return toolOK("projects loaded", map[string]any{
			"authenticated": true,
			"authStatus":    "authenticated",
			"remoteHost":    resolved.BaseURL,
			"projects":      projects,
			"total":         resp.Total,
			"nextCursor":    nextCursor,
		})

	case "project_detail":
		slug := strings.TrimSpace(in.ProjectSlug)
		if slug == "" {
			slug = st.UIPrefs.LastProjectSlug
		}
		if slug == "" {
			return toolError("ERR_VALIDATION", "projectSlug is required for project_detail", false, "")
		}
		client, resolved, err := s.resolveRemoteClient("")
		if err != nil {
			return toolOK("unauthenticated", s.unauthenticatedSnapshot(wsInfo, st, err))
		}
		slice, err := s.loadProjectDetailSlice(ctx, client, resolved.BaseURL, slug)
		if err != nil {
			return s.toolErrorFromErr(err)
		}
		slice["authenticated"] = true
		slice["authStatus"] = "authenticated"
		slice["remoteHost"] = resolved.BaseURL
		return toolOK("project detail loaded", slice)

	case "comments":
		slug := strings.TrimSpace(in.ProjectSlug)
		if slug == "" {
			slug = st.UIPrefs.LastProjectSlug
		}
		if slug == "" {
			return toolError("ERR_VALIDATION", "projectSlug is required for comments", false, "")
		}
		client, resolved, err := s.resolveRemoteClient("")
		if err != nil {
			return toolOK("unauthenticated", s.unauthenticatedSnapshot(wsInfo, st, err))
		}
		cResp, err := client.ListComments(ctx, slug, publisher.ListCommentsQuery{Limit: 50})
		if err != nil {
			return s.toolErrorFromErr(err)
		}
		return toolOK("comments loaded", map[string]any{
			"authenticated": true,
			"authStatus":    "authenticated",
			"remoteHost":    resolved.BaseURL,
			"comments":      formatCommentItems(cResp.Items),
		})

	default:
		return toolError("ERR_VALIDATION", "unsupported section: "+section, false, "")
	}
}

func (s *Server) toolAppAction(ctx context.Context, raw json.RawMessage) *CallToolResult {
	var in struct {
		Action  string          `json:"action"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return toolError("ERR_INVALID_REQUEST", "invalid arguments for devsite_app_action: "+err.Error(), false, "")
	}
	payload := in.Payload
	if len(payload) == 0 {
		payload = json.RawMessage("{}")
	}

	switch strings.TrimSpace(in.Action) {
	case "save_ui_prefs":
		var p struct {
			LastProjectSlug string `json:"lastProjectSlug"`
			ActiveTab       string `json:"activeTab"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return toolError("ERR_INVALID_REQUEST", "invalid payload for save_ui_prefs", false, "")
		}
		st, err := s.state.Update(func(cur *PluginState) {
			if p.LastProjectSlug != "" {
				cur.UIPrefs.LastProjectSlug = strings.TrimSpace(p.LastProjectSlug)
			}
			if p.ActiveTab != "" {
				cur.UIPrefs.ActiveTab = normalizeTab(p.ActiveTab)
			}
		})
		if err != nil {
			return s.toolErrorFromErr(err)
		}
		return toolOK("UI preferences saved", map[string]any{
			"uiPrefs":   st.UIPrefs,
			"activeTab": st.UIPrefs.ActiveTab,
		})

	case "publish_workspace":
		res := s.toolPublish(ctx, payload)
		if res.IsError {
			return res
		}
		// Hydrate updated bootstrap slice so the MCP App updates seamlessly.
		st := s.state.Load()
		wsInfo := s.inspectWorkspace(ctx)
		snap := s.buildBootstrapSnapshot(ctx, st.UIPrefs.LastProjectSlug, normalizeTab(st.UIPrefs.ActiveTab), wsInfo, st)
		snap["publishResult"] = res.StructuredContent
		return toolOK("工作区发布完成", snap)

	case "update_access":
		var p struct {
			ProjectSlug string `json:"projectSlug"`
			Access      string `json:"access"`
			Password    string `json:"password"`
			TTL         string `json:"ttl"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return toolError("ERR_INVALID_REQUEST", "invalid payload for update_access", false, "")
		}
		res := s.toolUpdateAccess(ctx, payload)
		if res.IsError {
			return res
		}
		return s.appDetailResponse(ctx, p.ProjectSlug, "访问策略已更新")

	case "create_share_link":
		var p struct {
			ProjectSlug string `json:"projectSlug"`
			Access      string `json:"access"`
			Password    string `json:"password"`
			TTL         string `json:"ttl"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return toolError("ERR_INVALID_REQUEST", "invalid payload for create_share_link", false, "")
		}
		callPayload, _ := json.Marshal(map[string]any{
			"projectSlug":     p.ProjectSlug,
			"access":          p.Access,
			"password":        p.Password,
			"ttl":             p.TTL,
			"createShareLink": true,
		})
		res := s.toolUpdateAccess(ctx, callPayload)
		if res.IsError {
			return res
		}
		return s.appDetailResponse(ctx, p.ProjectSlug, "已创建独立分享短链")

	case "revoke_share_link":
		var p struct {
			ProjectSlug string `json:"projectSlug"`
			ShareLinkID string `json:"shareLinkId"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return toolError("ERR_INVALID_REQUEST", "invalid payload for revoke_share_link", false, "")
		}
		callPayload, _ := json.Marshal(map[string]any{
			"projectSlug":       p.ProjectSlug,
			"revokeShareLinkId": p.ShareLinkID,
		})
		res := s.toolUpdateAccess(ctx, callPayload)
		if res.IsError {
			return res
		}
		return s.appDetailResponse(ctx, p.ProjectSlug, "已吊销分享短链")

	case "rollback_version":
		var p struct {
			ProjectSlug   string `json:"projectSlug"`
			TargetVersion int    `json:"targetVersion"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return toolError("ERR_INVALID_REQUEST", "invalid payload for rollback_version", false, "")
		}
		res := s.toolRollback(ctx, payload)
		if res.IsError {
			return res
		}
		return s.appDetailResponse(ctx, p.ProjectSlug, fmt.Sprintf("已回滚至 v%d", p.TargetVersion))

	case "resolve_comment":
		var p struct {
			ProjectSlug string `json:"projectSlug"`
			CommentID   string `json:"commentId"`
			Resolved    *bool  `json:"resolved"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return toolError("ERR_INVALID_REQUEST", "invalid payload for resolve_comment", false, "")
		}
		if strings.TrimSpace(p.ProjectSlug) == "" || strings.TrimSpace(p.CommentID) == "" {
			return toolError("ERR_VALIDATION", "projectSlug and commentId are required", false, "")
		}
		resolvedVal := true
		if p.Resolved != nil {
			resolvedVal = *p.Resolved
		}
		client, resolved, err := s.resolveRemoteClient("")
		if err != nil {
			return s.toolErrorFromErr(err)
		}
		if _, err := client.UpdateComment(ctx, p.ProjectSlug, p.CommentID, resolvedVal); err != nil {
			return s.toolErrorFromErr(err)
		}
		cResp, err := client.ListComments(ctx, p.ProjectSlug, publisher.ListCommentsQuery{Limit: 50})
		if err != nil {
			return s.toolErrorFromErr(err)
		}
		return toolOK("评论状态已更新", map[string]any{
			"authenticated": true,
			"authStatus":    "authenticated",
			"remoteHost":    resolved.BaseURL,
			"comments":      formatCommentItems(cResp.Items),
		})

	case "toggle_local_preview":
		res := s.toolLocalPreview(ctx, payload)
		if res.IsError {
			return res
		}
		wsInfo := s.inspectWorkspace(ctx)
		return toolOK("本地预览状态已更新", map[string]any{
			"workspace":      wsInfo,
			"localWorkspace": wsInfo,
			"localPreview":   res.StructuredContent,
		})

	case "delete_version":
		var p struct {
			ProjectSlug string `json:"projectSlug"`
			Version     int    `json:"version"`
		}
		if err := json.Unmarshal(payload, &p); err != nil || strings.TrimSpace(p.ProjectSlug) == "" || p.Version < 1 {
			return toolError("ERR_VALIDATION", "projectSlug and version (>= 1) are required", false, "")
		}
		callPayload, _ := json.Marshal(map[string]any{
			"projectSlug": p.ProjectSlug,
			"version":     p.Version,
			"confirmSlug": p.ProjectSlug,
		})
		res := s.toolDelete(ctx, callPayload)
		if res.IsError {
			return res
		}
		return s.appDetailResponse(ctx, p.ProjectSlug, fmt.Sprintf("已删除版本 v%d", p.Version))

	case "delete_project":
		var p struct {
			ProjectSlug string `json:"projectSlug"`
			ConfirmSlug string `json:"confirmSlug"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return toolError("ERR_INVALID_REQUEST", "invalid payload for delete_project", false, "")
		}
		res := s.toolDelete(ctx, payload)
		if res.IsError {
			return res
		}
		st := s.state.Load()
		wsInfo := s.inspectWorkspace(ctx)
		snap := s.buildBootstrapSnapshot(ctx, "", "overview", wsInfo, st)
		return toolOK("已删除项目", snap)

	default:
		return toolError("ERR_VALIDATION", "unsupported app action: "+in.Action, false, "")
	}
}

func (s *Server) appDetailResponse(ctx context.Context, slug, msg string) *CallToolResult {
	client, resolved, err := s.resolveRemoteClient("")
	if err != nil {
		return s.toolErrorFromErr(err)
	}
	slice, err := s.loadProjectDetailSlice(ctx, client, resolved.BaseURL, slug)
	if err != nil {
		return s.toolErrorFromErr(err)
	}
	slice["authenticated"] = true
	slice["authStatus"] = "authenticated"
	slice["remoteHost"] = resolved.BaseURL
	return toolOK(msg, slice)
}

func (s *Server) buildBootstrapSnapshot(ctx context.Context, preferredSlug, tab string, wsInfo map[string]any, st PluginState) map[string]any {
	wsRemote, _ := wsInfo["remote"].(string)
	client, resolved, err := s.resolveRemoteClient(wsRemote)
	if err != nil {
		snap := s.unauthenticatedSnapshot(wsInfo, st, err)
		snap["activeTab"] = tab
		return snap
	}

	listResp, err := client.ListProjects(ctx, "", 30, 0)
	if err != nil {
		if domain.IsCode(err, domain.ErrUnauthenticated) || domain.IsCode(err, domain.ErrTokenExpired) || domain.IsCode(err, domain.ErrTokenRevoked) {
			snap := s.unauthenticatedSnapshot(wsInfo, st, err)
			snap["activeTab"] = tab
			return snap
		}
		return map[string]any{
			"authenticated":  true,
			"authStatus":     "error",
			"remoteHost":     resolved.BaseURL,
			"errorMessage":   err.Error(),
			"activeTab":      tab,
			"uiPrefs":        st.UIPrefs,
			"workspace":      wsInfo,
			"localWorkspace": wsInfo,
		}
	}

	projects := make([]map[string]any, 0, len(listResp.Items))
	selectedSlug := preferredSlug
	foundSelected := false
	for _, p := range listResp.Items {
		projects = append(projects, formatProjectSummary(resolved.BaseURL, p))
		if selectedSlug != "" && p.Slug == selectedSlug {
			foundSelected = true
		}
	}
	if !foundSelected && len(listResp.Items) > 0 {
		selectedSlug = listResp.Items[0].Slug
	}

	snap := map[string]any{
		"authenticated":  true,
		"authStatus":     "authenticated",
		"remoteHost":     resolved.BaseURL,
		"activeTab":      tab,
		"uiPrefs":        st.UIPrefs,
		"workspace":      wsInfo,
		"localWorkspace": wsInfo,
		"projects":       projects,
	}

	if selectedSlug != "" {
		if slice, err := s.loadProjectDetailSlice(ctx, client, resolved.BaseURL, selectedSlug); err == nil {
			for k, v := range slice {
				snap[k] = v
			}
		}
	}
	return snap
}

func (s *Server) loadProjectDetailSlice(ctx context.Context, client *publisher.Client, baseURL, slug string) (map[string]any, error) {
	detail, err := client.GetProject(ctx, slug)
	if err != nil {
		return nil, err
	}
	verResp, err := client.ListVersions(ctx, slug)
	if err != nil {
		return nil, err
	}
	shareResp, _ := client.ListShares(ctx, slug)
	commentResp, _ := client.ListComments(ctx, slug, publisher.ListCommentsQuery{Limit: 50})

	var comments []map[string]any
	if commentResp != nil {
		comments = formatCommentItems(commentResp.Items)
	} else {
		comments = []map[string]any{}
	}

	return map[string]any{
		"activeProject": formatProjectSummary(baseURL, detail.ProjectItem),
		"versions":      formatVersionSummaries(baseURL, detail.Slug, verResp.Items, 30),
		"shareLinks":    formatShareSummaries(baseURL, shareResp),
		"comments":      comments,
	}, nil
}

func (s *Server) unauthenticatedSnapshot(wsInfo map[string]any, st PluginState, err error) map[string]any {
	return map[string]any{
		"authenticated":  false,
		"authStatus":     "unauthenticated",
		"uiPrefs":        st.UIPrefs,
		"workspace":      wsInfo,
		"localWorkspace": wsInfo,
		"projects":       []map[string]any{},
		"notice":         "未检测到有效的 DevSite 远端凭据，请在终端运行 `devsite login --remote https://your-devsite.example.com` 后刷新。",
		"errorMessage":   err.Error(),
	}
}
