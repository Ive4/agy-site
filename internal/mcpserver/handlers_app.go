package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/publisher"
)

func (s *Server) toolAppState(ctx context.Context, raw json.RawMessage) *CallToolResult {
	var in struct {
		Section     string `json:"section"`
		ProjectSlug string `json:"projectSlug"`
		ProtoID     string `json:"protoId"`
		Cursor      string `json:"cursor"`
		Query       string `json:"query"`
		Folder      string `json:"folder"`
		Status      string `json:"status"`
		Version     int    `json:"version"`
		FromVersion int    `json:"fromVersion"`
		ToVersion   int    `json:"toVersion"`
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
		if pid := strings.TrimSpace(in.ProtoID); pid != "" {
			snapshot = s.applyActivePrototype(ctx, snapshot, pid, st)
		}
		return toolOK("bootstrap state loaded", snapshot)

	case "prototype_detail":
		pid := strings.TrimSpace(in.ProtoID)
		if pid == "" {
			pid = st.LastProtoID
		}
		snapshot := s.buildBootstrapSnapshot(ctx, st.UIPrefs.LastProjectSlug, normalizeTab(st.UIPrefs.ActiveTab), wsInfo, st)
		if pid != "" {
			snapshot = s.applyActivePrototype(ctx, snapshot, pid, st)
		}
		return toolOK("prototype detail loaded", snapshot)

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
			"connected":     true,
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
		slice["connected"] = true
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
			"connected":     true,
			"authStatus":    "authenticated",
			"remoteHost":    resolved.BaseURL,
			"comments":      formatCommentItems(cResp.Items),
		})

	case "remote_projects":
		client, resolved, err := s.resolveRemoteClient("")
		if err != nil {
			return toolOK("unauthenticated", s.unauthenticatedSnapshot(wsInfo, st, err))
		}
		offset := 0
		if v, err := strconv.Atoi(strings.TrimSpace(in.Cursor)); err == nil && v >= 0 {
			offset = v
		}
		resp, err := client.ListProjectsFiltered(ctx, publisher.ListProjectsFilter{
			Query:  strings.TrimSpace(in.Query),
			Folder: strings.TrimSpace(in.Folder),
			Status: strings.TrimSpace(in.Status),
			Limit:  50,
			Offset: offset,
		})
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
		return toolOK("remote projects loaded", map[string]any{
			"authenticated":  true,
			"connected":      true,
			"authStatus":     "authenticated",
			"remoteHost":     resolved.BaseURL,
			"remoteProjects": projects,
			"remoteFolders":  resp.Folders,
			"tags":           resp.Tags,
			"total":          resp.Total,
			"nextCursor":     nextCursor,
		})

	case "remote_detail":
		slug := strings.TrimSpace(in.ProjectSlug)
		if slug == "" {
			slug = st.UIPrefs.LastProjectSlug
		}
		if slug == "" {
			return toolError("ERR_VALIDATION", "projectSlug is required for remote_detail", false, "")
		}
		client, resolved, err := s.resolveRemoteClient("")
		if err != nil {
			return toolOK("unauthenticated", s.unauthenticatedSnapshot(wsInfo, st, err))
		}
		slice, err := s.loadProjectDetailSlice(ctx, client, resolved.BaseURL, slug)
		if err != nil {
			return s.toolErrorFromErr(err)
		}
		if brief, err := client.GetSpecBrief(ctx, slug, in.Version); err == nil {
			slice["specBrief"] = brief
		}
		if pages, err := client.GetPages(ctx, slug, in.Version); err == nil {
			slice["siteMap"] = pages
		}
		slice["authenticated"] = true
		slice["connected"] = true
		slice["authStatus"] = "authenticated"
		slice["remoteHost"] = resolved.BaseURL
		slice["activeDetail"] = s.buildActiveDetail(slug, slice)
		return toolOK("remote detail loaded", slice)

	case "remote_diff":
		slug := strings.TrimSpace(in.ProjectSlug)
		if slug == "" {
			slug = st.UIPrefs.LastProjectSlug
		}
		if slug == "" {
			return toolError("ERR_VALIDATION", "projectSlug is required for remote_diff", false, "")
		}
		client, resolved, err := s.resolveRemoteClient("")
		if err != nil {
			return toolOK("unauthenticated", s.unauthenticatedSnapshot(wsInfo, st, err))
		}
		diff, err := client.DiffVersions(ctx, slug, in.FromVersion, in.ToVersion)
		if err != nil {
			return s.toolErrorFromErr(err)
		}
		return toolOK("remote diff loaded", map[string]any{
			"authenticated": true,
			"connected":     true,
			"authStatus":    "authenticated",
			"remoteHost":    resolved.BaseURL,
			"projectSlug":   slug,
			"diff":          diff,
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
	case "probe_server":
		return s.appProbeServer(ctx, payload)

	case "connect_server":
		return s.appConnectServer(ctx, payload)

	case "disconnect_server":
		return s.appDisconnectServer(ctx)

	case "publish_prototype":
		return s.appPublishPrototype(ctx, payload)

	case "unpublish_prototype":
		return s.appUnpublishPrototype(ctx, payload)

	case "select_prototype":
		return s.appSelectPrototype(ctx, payload)

	case "refresh_prototypes":
		st := s.state.Load()
		wsInfo := s.inspectWorkspace(ctx)
		snap := s.buildBootstrapSnapshot(ctx, st.UIPrefs.LastProjectSlug, normalizeTab(st.UIPrefs.ActiveTab), wsInfo, st)
		return toolOK("已刷新本地原型列表", snap)

	case "save_ui_prefs":
		var p struct {
			LastProjectSlug string `json:"lastProjectSlug"`
			ActiveTab       string `json:"activeTab"`
			LastProtoID     string `json:"lastProtoId"`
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
			if p.LastProtoID != "" {
				cur.LastProtoID = strings.TrimSpace(p.LastProtoID)
			}
		})
		if err != nil {
			return s.toolErrorFromErr(err)
		}
		return toolOK("UI preferences saved", map[string]any{
			"uiPrefs":     st.UIPrefs,
			"activeTab":   st.UIPrefs.ActiveTab,
			"lastProtoId": st.LastProtoID,
		})

	case "publish_workspace":
		res := s.toolPublish(ctx, payload)
		if res.IsError {
			return res
		}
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
		// Keep local binding's published version synced after rollback.
		_, _ = s.state.Update(func(cur *PluginState) {
			for k, b := range cur.Bindings {
				if b.ProjectSlug == p.ProjectSlug {
					b.LastPublishedVer = p.TargetVersion
					cur.Bindings[k] = b
				}
			}
		})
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
		comments := formatCommentItems(cResp.Items)
		detail, _ := s.loadProjectDetailSlice(ctx, client, resolved.BaseURL, p.ProjectSlug)
		out := map[string]any{
			"authenticated": true,
			"connected":     true,
			"authStatus":    "authenticated",
			"remoteHost":    resolved.BaseURL,
			"comments":      comments,
		}
		if detail != nil {
			out["activeDetail"] = s.buildActiveDetail(p.ProjectSlug, detail)
		}
		st := s.state.Load()
		wsInfo := s.inspectWorkspace(ctx)
		snap := s.buildBootstrapSnapshot(ctx, st.UIPrefs.LastProjectSlug, normalizeTab(st.UIPrefs.ActiveTab), wsInfo, st)
		out["prototypes"] = snap["prototypes"]
		return toolOK("评论状态已更新", out)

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

	case "select_remote_project":
		var p struct {
			ProjectSlug string `json:"projectSlug"`
			Version     int    `json:"version"`
		}
		if err := json.Unmarshal(payload, &p); err != nil || strings.TrimSpace(p.ProjectSlug) == "" {
			return toolError("ERR_VALIDATION", "projectSlug is required for select_remote_project", false, "")
		}
		slug := strings.TrimSpace(p.ProjectSlug)
		_, _ = s.state.Update(func(cur *PluginState) {
			cur.UIPrefs.LastProjectSlug = slug
		})
		client, resolved, err := s.resolveRemoteClient("")
		if err != nil {
			return s.toolErrorFromErr(err)
		}
		slice, err := s.loadProjectDetailSlice(ctx, client, resolved.BaseURL, slug)
		if err != nil {
			return s.toolErrorFromErr(err)
		}
		if brief, err := client.GetSpecBrief(ctx, slug, p.Version); err == nil {
			slice["specBrief"] = brief
		}
		if pages, err := client.GetPages(ctx, slug, p.Version); err == nil {
			slice["siteMap"] = pages
		}
		slice["authenticated"] = true
		slice["connected"] = true
		slice["authStatus"] = "authenticated"
		slice["remoteHost"] = resolved.BaseURL
		slice["activeDetail"] = s.buildActiveDetail(slug, slice)
		return toolOK("已切换远端项目", slice)

	case "create_annotation":
		var m map[string]any
		if err := json.Unmarshal(payload, &m); err != nil {
			return toolError("ERR_INVALID_REQUEST", "invalid payload for create_annotation", false, "")
		}
		m["action"] = "create"
		b, _ := json.Marshal(m)
		return s.toolAnnotate(ctx, b)

	case "reply_comment":
		var m map[string]any
		if err := json.Unmarshal(payload, &m); err != nil {
			return toolError("ERR_INVALID_REQUEST", "invalid payload for reply_comment", false, "")
		}
		m["action"] = "reply"
		b, _ := json.Marshal(m)
		return s.toolAnnotate(ctx, b)

	case "update_demand_status":
		var m map[string]any
		if err := json.Unmarshal(payload, &m); err != nil {
			return toolError("ERR_INVALID_REQUEST", "invalid payload for update_demand_status", false, "")
		}
		m["action"] = "set_status"
		b, _ := json.Marshal(m)
		return s.toolAnnotate(ctx, b)

	case "upsert_page_spec":
		var m map[string]any
		if err := json.Unmarshal(payload, &m); err != nil {
			return toolError("ERR_INVALID_REQUEST", "invalid payload for upsert_page_spec", false, "")
		}
		m["action"] = "upsert_page_spec"
		b, _ := json.Marshal(m)
		return s.toolAnnotate(ctx, b)

	case "pull_project":
		return s.toolPull(ctx, payload)

	case "diff_versions":
		return s.toolDiffVersions(ctx, payload)

	default:
		return toolError("ERR_VALIDATION", "unsupported app action: "+in.Action, false, "")
	}
}

func (s *Server) appProbeServer(ctx context.Context, payload json.RawMessage) *CallToolResult {
	var in struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(payload, &in); err != nil {
		return toolError("ERR_INVALID_REQUEST", "invalid payload for probe_server", false, "")
	}
	baseURL := config.NormalizeBaseURL(in.URL)
	if baseURL == "" {
		return toolError("ERR_VALIDATION", "请输入服务端地址", false, "")
	}
	if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		baseURL = "https://" + baseURL
	}
	client := s.clientFactory(baseURL, "")
	hz, err := client.Healthz(ctx)
	if err != nil {
		return toolError("ERR_REMOTE_UNREACHABLE", "无法连接到该服务端，请检查地址与网络状态", true, "")
	}
	return toolOK("服务端在线", map[string]any{
		"ok":      true,
		"baseUrl": baseURL,
		"version": hz.Version,
		"message": "服务在线",
	})
}

func (s *Server) appConnectServer(ctx context.Context, payload json.RawMessage) *CallToolResult {
	var in struct {
		URL      string `json:"url"`
		Mode     string `json:"mode"`
		Password string `json:"password"`
		Token    string `json:"token"`
	}
	if err := json.Unmarshal(payload, &in); err != nil {
		return toolError("ERR_INVALID_REQUEST", "invalid payload for connect_server", false, "")
	}
	baseURL := config.NormalizeBaseURL(in.URL)
	if baseURL == "" {
		return toolError("ERR_VALIDATION", "请输入服务端地址", false, "")
	}
	if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		baseURL = "https://" + baseURL
	}
	mode := strings.ToLower(strings.TrimSpace(in.Mode))
	if mode == "" {
		mode = "password"
	}

	var plainToken string
	switch mode {
	case "password":
		if strings.TrimSpace(in.Password) == "" {
			return toolError("ERR_VALIDATION", "请输入管理员密码", false, "")
		}
		hostLabel, _ := os.Hostname()
		if hostLabel == "" {
			hostLabel = "local"
		}
		tokenName := "agy-plugin-" + hostLabel
		client := s.clientFactory(baseURL, "")
		minted, err := client.LoginAndMintToken(ctx, in.Password, tokenName)
		if err != nil {
			appErr := domain.AsAppError(err)
			if appErr.Code == domain.ErrUnauthenticated || appErr.Code == domain.ErrForbidden {
				return toolError("ERR_AUTH_FAILED", "管理员密码不正确，请重试", false, "")
			}
			return toolError("ERR_REMOTE_UNREACHABLE", "连接服务端失败："+appErr.Message, appErr.Retryable, "")
		}
		plainToken = minted

	case "token":
		rawTok := strings.TrimSpace(in.Token)
		if rawTok == "" {
			return toolError("ERR_VALIDATION", "请输入 API Token", false, "")
		}
		client := s.clientFactory(baseURL, rawTok)
		if _, err := client.Healthz(ctx); err != nil {
			return toolError("ERR_REMOTE_UNREACHABLE", "无法连接到该服务端", true, "")
		}
		if _, err := client.ListProjects(ctx, "", 1, 0); err != nil {
			return toolError("ERR_AUTH_FAILED", "API Token 无效或已过期", false, "")
		}
		plainToken = rawTok

	default:
		return toolError("ERR_VALIDATION", "unsupported connect mode: "+mode, false, "")
	}

	cf, _, err := config.LoadCredentials(s.opts.DevSiteDir)
	if err != nil {
		return s.toolErrorFromErr(err)
	}
	cf.SetRemote("default", baseURL, plainToken, true)
	if err := config.SaveCredentials(s.opts.DevSiteDir, cf); err != nil {
		return s.toolErrorFromErr(err)
	}

	// Return fresh bootstrap snapshot; NEVER include plainToken or password.
	st := s.state.Load()
	wsInfo := s.inspectWorkspace(ctx)
	snap := s.buildBootstrapSnapshot(ctx, st.UIPrefs.LastProjectSlug, normalizeTab(st.UIPrefs.ActiveTab), wsInfo, st)
	return toolOK("已连接至 DevSite 服务端", snap)
}

func (s *Server) appDisconnectServer(ctx context.Context) *CallToolResult {
	cf, _, err := config.LoadCredentials(s.opts.DevSiteDir)
	if err != nil {
		return s.toolErrorFromErr(err)
	}
	if cf.ActiveRemote != "" {
		cf.DeleteRemote(cf.ActiveRemote)
	} else if len(cf.Remotes) > 0 {
		for k := range cf.Remotes {
			cf.DeleteRemote(k)
		}
	}
	if err := config.SaveCredentials(s.opts.DevSiteDir, cf); err != nil {
		return s.toolErrorFromErr(err)
	}
	st := s.state.Load()
	wsInfo := s.inspectWorkspace(ctx)
	snap := s.buildBootstrapSnapshot(ctx, "", normalizeTab(st.UIPrefs.ActiveTab), wsInfo, st)
	return toolOK("已断开服务端连接", snap)
}

func (s *Server) appPublishPrototype(ctx context.Context, payload json.RawMessage) *CallToolResult {
	var in struct {
		ProtoID string `json:"protoId"`
		Note    string `json:"note"`
	}
	if err := json.Unmarshal(payload, &in); err != nil {
		return toolError("ERR_INVALID_REQUEST", "invalid payload for publish_prototype", false, "")
	}

	client, resolved, err := s.resolveRemoteClient("")
	if err != nil {
		return toolError("ERR_AUTH_REQUIRED", "尚未连接 DevSite 服务端", false, "")
	}

	protos := s.discoverPrototypes()
	protoID := strings.TrimSpace(in.ProtoID)
	var target *DiscoveredPrototype
	for i := range protos {
		if protos[i].ID == protoID || (protoID == "" && i == 0) {
			target = &protos[i]
			break
		}
	}
	if target == nil {
		return toolError("ERR_PROJECT_NOT_FOUND", "未找到对应的本地原型，请刷新重试", false, "")
	}

	st := s.state.Load()
	binding, hasBinding := st.Bindings[target.ID]
	normRemote := config.NormalizeBaseURL(resolved.BaseURL)
	slug := ""
	isFirst := true

	if hasBinding && config.NormalizeBaseURL(binding.RemoteBaseURL) == normRemote && binding.ProjectSlug != "" {
		// Verify remote project still exists before updating; otherwise mint a fresh random slug.
		if _, err := client.GetProject(ctx, binding.ProjectSlug); err == nil {
			slug = binding.ProjectSlug
			isFirst = false
		}
	}
	if slug == "" {
		slug = GenerateRandomSlug()
		isFirst = true
	}

	note := strings.TrimSpace(in.Note)
	if note == "" {
		if isFirst {
			note = "首次发布为在线站点"
		} else {
			note = "同步本地最新改动"
		}
	}

	eng := s.newPublisherEngine(client)
	receipt, err := eng.Publish(ctx, publisher.PublishOptions{
		TargetDir:      target.TargetPath,
		Entry:          target.Entry,
		ProjectSlug:    slug,
		ProjectName:    target.Title,
		Remote:         resolved.BaseURL,
		Changelog:      note,
		SkipBuild:      true,
		BlockOnSecrets: true,
		NoWriteConfig:  true,
	})
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	st, _ = s.state.Update(func(cur *PluginState) {
		cur.LastProtoID = target.ID
		cur.UIPrefs.LastProjectSlug = receipt.ProjectSlug
		cur.LastPublished[receipt.ProjectSlug] = receipt.VersionNum
		cur.Bindings[target.ID] = PrototypeBinding{
			ProtoID:          target.ID,
			TargetPath:       target.TargetPath,
			Title:            target.Title,
			ProjectSlug:      receipt.ProjectSlug,
			RemoteBaseURL:    normRemote,
			LastPublishedVer: receipt.VersionNum,
			LastContentHash:  target.ContentHash,
			PublishedAt:      now,
		}
	})

	wsInfo := s.inspectWorkspace(ctx)
	snap := s.buildBootstrapSnapshot(ctx, receipt.ProjectSlug, normalizeTab(st.UIPrefs.ActiveTab), wsInfo, st)
	snap = s.applyActivePrototype(ctx, snap, target.ID, st)
	snap["publishResult"] = map[string]any{
		"protoId":        target.ID,
		"projectSlug":    receipt.ProjectSlug,
		"version":        receipt.VersionNum,
		"siteUrl":        receipt.LatestURL,
		"versionUrl":     receipt.VersionURL,
		"isFirstPublish": isFirst,
		"uploadedBlobs":  receipt.UploadedBlobs,
		"reusedBlobs":    receipt.ReusedBlobs,
	}
	return toolOK(fmt.Sprintf("已发布 %s（v%d）", target.Title, receipt.VersionNum), snap)
}

func (s *Server) appUnpublishPrototype(ctx context.Context, payload json.RawMessage) *CallToolResult {
	var in struct {
		ProtoID string `json:"protoId"`
	}
	if err := json.Unmarshal(payload, &in); err != nil || strings.TrimSpace(in.ProtoID) == "" {
		return toolError("ERR_VALIDATION", "protoId is required", false, "")
	}

	st := s.state.Load()
	binding, ok := st.Bindings[strings.TrimSpace(in.ProtoID)]
	if ok && binding.ProjectSlug != "" {
		if client, _, err := s.resolveRemoteClient(""); err == nil {
			if delErr := client.DeleteProject(ctx, binding.ProjectSlug); delErr != nil && !domain.IsCode(delErr, domain.ErrProjectNotFound) {
				return s.toolErrorFromErr(delErr)
			}
		}
	}

	st, _ = s.state.Update(func(cur *PluginState) {
		delete(cur.Bindings, strings.TrimSpace(in.ProtoID))
		if binding.ProjectSlug != "" {
			delete(cur.LastPublished, binding.ProjectSlug)
			if cur.UIPrefs.LastProjectSlug == binding.ProjectSlug {
				cur.UIPrefs.LastProjectSlug = ""
			}
		}
	})

	wsInfo := s.inspectWorkspace(ctx)
	snap := s.buildBootstrapSnapshot(ctx, "", normalizeTab(st.UIPrefs.ActiveTab), wsInfo, st)
	snap = s.applyActivePrototype(ctx, snap, strings.TrimSpace(in.ProtoID), st)
	return toolOK("已下线并删除站点（本地原型仍保留）", snap)
}

func (s *Server) appSelectPrototype(ctx context.Context, payload json.RawMessage) *CallToolResult {
	var in struct {
		ProtoID string `json:"protoId"`
	}
	if err := json.Unmarshal(payload, &in); err != nil || strings.TrimSpace(in.ProtoID) == "" {
		return toolError("ERR_VALIDATION", "protoId is required", false, "")
	}
	pid := strings.TrimSpace(in.ProtoID)
	st, _ := s.state.Update(func(cur *PluginState) {
		cur.LastProtoID = pid
		if b, ok := cur.Bindings[pid]; ok && b.ProjectSlug != "" {
			cur.UIPrefs.LastProjectSlug = b.ProjectSlug
		}
	})
	wsInfo := s.inspectWorkspace(ctx)
	snap := s.buildBootstrapSnapshot(ctx, st.UIPrefs.LastProjectSlug, normalizeTab(st.UIPrefs.ActiveTab), wsInfo, st)
	snap = s.applyActivePrototype(ctx, snap, pid, st)
	return toolOK("已切换原型", snap)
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
	slice["connected"] = true
	slice["authStatus"] = "authenticated"
	slice["remoteHost"] = resolved.BaseURL
	slice["activeDetail"] = s.buildActiveDetail(slug, slice)
	st := s.state.Load()
	wsInfo := s.inspectWorkspace(ctx)
	snap := s.buildBootstrapSnapshot(ctx, slug, normalizeTab(st.UIPrefs.ActiveTab), wsInfo, st)
	slice["prototypes"] = snap["prototypes"]
	return toolOK(msg, slice)
}

func (s *Server) buildBootstrapSnapshot(ctx context.Context, preferredSlug, tab string, wsInfo map[string]any, st PluginState) map[string]any {
	origin := s.previewOrigin()
	discovered := s.discoverPrototypes()

	wsRemote, _ := wsInfo["remote"].(string)
	client, resolved, authErr := s.resolveRemoteClient(wsRemote)
	connected := authErr == nil && client != nil && resolved != nil

	remoteBySlug := map[string]publisher.ProjectItem{}
	remoteBase := ""
	authStatus := "unauthenticated"
	errMsg := ""
	projects := []map[string]any{}
	remoteFolders := []string{}

	if connected {
		remoteBase = config.NormalizeBaseURL(resolved.BaseURL)
		listResp, err := client.ListProjects(ctx, "", 50, 0)
		if err != nil {
			if domain.IsCode(err, domain.ErrUnauthenticated) || domain.IsCode(err, domain.ErrTokenExpired) || domain.IsCode(err, domain.ErrTokenRevoked) {
				connected = false
				authStatus = "unauthenticated"
				errMsg = err.Error()
			} else {
				authStatus = "error"
				errMsg = err.Error()
			}
		} else {
			authStatus = "authenticated"
			if len(listResp.Folders) > 0 {
				remoteFolders = append(remoteFolders, listResp.Folders...)
			}
			for _, p := range listResp.Items {
				remoteBySlug[p.Slug] = p
				projects = append(projects, formatProjectSummary(resolved.BaseURL, p))
			}
		}
	} else if authErr != nil {
		errMsg = authErr.Error()
	}

	protoItems := make([]map[string]any, 0, len(discovered))
	for _, dp := range discovered {
		previewURL := ""
		if origin != "" {
			previewURL = origin + "/local-preview/" + dp.ID + "/"
		}
		item := map[string]any{
			"id":           dp.ID,
			"title":        dp.Title,
			"entry":        dp.Entry,
			"singleFile":   dp.SingleFile,
			"lastModified": dp.LastModified.UTC().Format(time.RFC3339),
			"previewUrl":   previewURL,
			"status":       "draft",
			"published":    false,
			"dirty":        false,
		}
		if b, ok := st.Bindings[dp.ID]; ok && b.ProjectSlug != "" {
			normBindRemote := config.NormalizeBaseURL(b.RemoteBaseURL)
			if connected && normBindRemote == remoteBase {
				if rp, exists := remoteBySlug[b.ProjectSlug]; exists {
					siteURL := rp.LatestURL
					if siteURL == "" {
						siteURL = remoteBase + "/s/" + rp.Slug + "/"
					}
					dirty := b.LastContentHash == "" || b.LastContentHash != dp.ContentHash
					status := "synced"
					if dirty {
						status = "dirty"
					}
					item["published"] = true
					item["dirty"] = dirty
					item["status"] = status
					item["projectSlug"] = rp.Slug
					item["siteUrl"] = siteURL
					item["activeVersion"] = rp.ActiveVersionNum
					item["access"] = string(rp.AccessMode)
					if rp.ExpiresAt != nil {
						item["expiresAt"] = rp.ExpiresAt.UTC().Format(time.RFC3339)
					}
				}
			} else if !connected && b.LastPublishedVer > 0 {
				item["projectSlug"] = b.ProjectSlug
				item["activeVersion"] = b.LastPublishedVer
			}
		}
		protoItems = append(protoItems, item)
	}

	activeProtoID := ""
	if st.LastProtoID != "" {
		for _, it := range protoItems {
			if it["id"] == st.LastProtoID {
				activeProtoID = st.LastProtoID
				break
			}
		}
	}
	if activeProtoID == "" && len(protoItems) > 0 {
		activeProtoID, _ = protoItems[0]["id"].(string)
	}

	defaultMode := "product"
	if len(protoItems) == 0 && connected && authStatus == "authenticated" {
		defaultMode = "dev"
	}

	snap := map[string]any{
		"authenticated":  connected && authStatus == "authenticated",
		"connected":      connected && authStatus == "authenticated",
		"authStatus":     authStatus,
		"remoteHost":     remoteBase,
		"previewOrigin":  origin,
		"activeTab":      tab,
		"defaultMode":    defaultMode,
		"uiPrefs":        st.UIPrefs,
		"workspace":      wsInfo,
		"localWorkspace": wsInfo,
		"projects":       projects,
		"remoteProjects": projects,
		"remoteFolders":  remoteFolders,
		"prototypes":     protoItems,
		"activeProtoId":  activeProtoID,
	}
	if errMsg != "" && authStatus != "authenticated" {
		snap["errorMessage"] = errMsg
	}
	if !connected {
		snap["notice"] = "未检测到有效的 DevSite 远端凭据，可在面板内输入服务端地址直接连接。"
	}

	if connected && authStatus == "authenticated" {
		selectedSlug := preferredSlug
		if selectedSlug != "" {
			if _, ok := remoteBySlug[selectedSlug]; !ok {
				selectedSlug = ""
			}
		}
		if selectedSlug == "" && activeProtoID != "" {
			if b, ok := st.Bindings[activeProtoID]; ok && config.NormalizeBaseURL(b.RemoteBaseURL) == remoteBase {
				if _, exists := remoteBySlug[b.ProjectSlug]; exists {
					selectedSlug = b.ProjectSlug
				}
			}
		}
		if selectedSlug == "" && len(projects) > 0 {
			selectedSlug, _ = projects[0]["projectSlug"].(string)
		}
		if selectedSlug != "" {
			if slice, err := s.loadProjectDetailSlice(ctx, client, remoteBase, selectedSlug); err == nil {
				for k, v := range slice {
					snap[k] = v
				}
			}
		}
	}

	if activeProtoID != "" {
		snap = s.applyActivePrototype(ctx, snap, activeProtoID, st)
	}
	return snap
}

func (s *Server) applyActivePrototype(ctx context.Context, snap map[string]any, protoID string, st PluginState) map[string]any {
	items, _ := snap["prototypes"].([]map[string]any)
	var activeItem map[string]any
	for _, it := range items {
		if id, _ := it["id"].(string); id == protoID {
			activeItem = it
			break
		}
	}
	if activeItem == nil && len(items) > 0 {
		activeItem = items[0]
		protoID, _ = activeItem["id"].(string)
	}
	if activeItem == nil {
		return snap
	}

	snap["activeProtoId"] = protoID
	snap["activeProto"] = activeItem

	slug, _ := activeItem["projectSlug"].(string)
	pub, _ := activeItem["published"].(bool)
	connected, _ := snap["connected"].(bool)
	if !pub || slug == "" || !connected {
		delete(snap, "activeDetail")
		return snap
	}

	client, resolved, err := s.resolveRemoteClient("")
	if err != nil {
		delete(snap, "activeDetail")
		return snap
	}
	detailSlice, err := s.loadProjectDetailSlice(ctx, client, resolved.BaseURL, slug)
	if err != nil {
		delete(snap, "activeDetail")
		return snap
	}
	detail := s.buildActiveDetail(slug, detailSlice)
	snap["activeDetail"] = detail
	// Sync open comments count onto the matching prototype entry.
	if openCnt, ok := detail["openCommentsCount"].(int); ok {
		activeItem["openCommentsCount"] = openCnt
	}
	// Keep legacy fields aligned when viewing a bound prototype.
	for k, v := range detailSlice {
		snap[k] = v
	}
	return snap
}

func (s *Server) buildActiveDetail(slug string, slice map[string]any) map[string]any {
	origin := s.previewOrigin()
	proj, _ := slice["activeProject"].(map[string]any)
	rawVers, _ := slice["versions"].([]map[string]any)
	vers := make([]map[string]any, 0, len(rawVers))
	for _, v := range rawVers {
		cp := make(map[string]any, len(v)+1)
		for k, val := range v {
			cp[k] = val
		}
		if origin != "" {
			if vn, ok := v["version"].(int); ok && vn > 0 {
				cp["previewUrl"] = fmt.Sprintf("%s/remote-version/%s/%d/", origin, slug, vn)
			}
		}
		vers = append(vers, cp)
	}
	comments, _ := slice["comments"].([]map[string]any)
	openCount := 0
	for _, c := range comments {
		if resolved, _ := c["resolved"].(bool); !resolved {
			openCount++
		}
	}
	out := map[string]any{
		"projectSlug":       slug,
		"versions":          vers,
		"comments":          comments,
		"openCommentsCount": openCount,
	}
	if proj != nil {
		out["siteUrl"] = proj["previewUrl"]
		out["activeVersion"] = proj["activeVersion"]
		out["access"] = proj["access"]
		if exp, ok := proj["expiresAt"]; ok {
			out["expiresAt"] = exp
		}
	}
	return out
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
	snap := s.buildBootstrapSnapshot(context.Background(), "", normalizeTab(st.UIPrefs.ActiveTab), wsInfo, st)
	snap["authenticated"] = false
	snap["connected"] = false
	snap["authStatus"] = "unauthenticated"
	snap["notice"] = "未检测到有效的 DevSite 远端凭据，可在面板内输入服务端地址直接连接。"
	if err != nil {
		snap["errorMessage"] = err.Error()
	}
	return snap
}
