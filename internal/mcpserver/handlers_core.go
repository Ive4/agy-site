package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/publisher"
)

func (s *Server) toolPublish(ctx context.Context, raw json.RawMessage) *CallToolResult {
	var in struct {
		Dir         string `json:"dir"`
		ProjectSlug string `json:"projectSlug"`
		Entry       string `json:"entry"`
		Note        string `json:"note"`
		Changelog   string `json:"changelog"`
		Access      string `json:"access"`
		Password    string `json:"password"`
		TTL         string `json:"ttl"`
		RunBuild    bool   `json:"runBuild"`
		DryRun      bool   `json:"dryRun"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return toolError("ERR_INVALID_REQUEST", "invalid arguments for devsite_publish: "+err.Error(), false, "")
	}

	targetDir := s.resolveDir(in.Dir)
	changelog := strings.TrimSpace(in.Note)
	if changelog == "" {
		changelog = strings.TrimSpace(in.Changelog)
	}

	var accessMode domain.AccessMode
	if strings.TrimSpace(in.Access) != "" {
		accessMode = domain.AccessMode(strings.TrimSpace(in.Access))
		if err := domain.ValidateAccessMode(accessMode); err != nil {
			return s.toolErrorFromErr(err)
		}
	}

	// Pre-resolve workspace config for preferred remote if configured.
	wsRemote := ""
	if wsCfg, _, err := config.LoadWorkspaceConfigOptional(targetDir); err == nil && wsCfg != nil {
		wsRemote = wsCfg.Remote
	}

	client, _, err := s.resolveRemoteClient(wsRemote)
	if err != nil {
		return s.toolErrorFromErr(err)
	}
	eng := s.newPublisherEngine(client)

	pubOpts := publisher.PublishOptions{
		TargetDir:   targetDir,
		ProjectSlug: strings.TrimSpace(in.ProjectSlug),
		Remote:      wsRemote,
		Entry:       strings.TrimSpace(in.Entry),
		Changelog:   changelog,
		AccessMode:  accessMode,
		Password:    in.Password,
		TTL:         strings.TrimSpace(in.TTL),
		SkipBuild:   !in.RunBuild,
	}

	if in.DryRun {
		plan, err := eng.Plan(ctx, pubOpts)
		if err != nil {
			return s.toolErrorFromErr(err)
		}
		text := fmt.Sprintf(
			"Dry-Run 扫描通过：projectSlug=%s，文件数=%d，总大小=%d B，待上传块=%d（%d B），复用块=%d。",
			plan.ProjectSlug, len(plan.Files), plan.TotalBytes, len(plan.MissingBlobs), plan.UploadBytes, plan.ReusedBlobs,
		)
		return toolOK(text, map[string]any{
			"dryRun":       true,
			"projectSlug":  plan.ProjectSlug,
			"entry":        plan.EntryPath,
			"sourceType":   plan.SourceType,
			"manifestHash": plan.ManifestSHA256,
			"stats": map[string]any{
				"totalFiles":    len(plan.Files),
				"missingBlobs":  len(plan.MissingBlobs),
				"reusedBlobs":   plan.ReusedBlobs,
				"uploadedBytes": plan.UploadBytes,
				"totalBytes":    plan.TotalBytes,
			},
			"warnings": plan.Warnings,
		})
	}

	// Capture active version before publish to detect manifest deduplication.
	prevManifest := ""
	prevVersionNum := 0
	if slugHint := strings.TrimSpace(in.ProjectSlug); slugHint != "" {
		if detail, err := client.GetProject(ctx, slugHint); err == nil && detail != nil && detail.ActiveVersion != nil {
			prevManifest = detail.ActiveVersion.ManifestSHA256
			prevVersionNum = detail.ActiveVersion.VersionNum
		}
	}

	receipt, err := eng.Publish(ctx, pubOpts)
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	deduplicated := receipt.UploadedBlobs == 0 && prevManifest != "" && prevManifest == receipt.ManifestSHA256 && prevVersionNum == receipt.VersionNum

	// Persist latest published slug/version into ${PLUGIN_DATA}/state.json.
	_, _ = s.state.Update(func(st *PluginState) {
		st.UIPrefs.LastProjectSlug = receipt.ProjectSlug
		st.LastPublished[receipt.ProjectSlug] = receipt.VersionNum
	})

	expiresStr := ""
	if receipt.ExpiresAt != nil {
		expiresStr = receipt.ExpiresAt.UTC().Format(time.RFC3339)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "发布成功：**%s** · `v%d`", receipt.ProjectSlug, receipt.VersionNum)
	if deduplicated {
		b.WriteString("（内容无变更，已幂等复用）")
	}
	fmt.Fprintf(&b, "\n- 预览链接: %s", receipt.LatestURL)
	fmt.Fprintf(&b, "\n- 版本链接: %s", receipt.VersionURL)
	fmt.Fprintf(&b, "\n- 访问策略: %s", receipt.AccessMode)
	if expiresStr != "" {
		fmt.Fprintf(&b, "（过期时间: %s）", expiresStr)
	}
	fmt.Fprintf(&b, "\n- 增量统计: 新传 %d 块 / 复用 %d 块 / 总大小 %d B", receipt.UploadedBlobs, receipt.ReusedBlobs, receipt.TotalBytes)

	structured := map[string]any{
		"projectSlug":  receipt.ProjectSlug,
		"version":      receipt.VersionNum,
		"manifestHash": receipt.ManifestSHA256,
		"deduplicated": deduplicated,
		"previewUrl":   receipt.LatestURL,
		"versionUrl":   receipt.VersionURL,
		"sandboxUrl":   receipt.SandboxURL,
		"access":       receipt.AccessMode,
		"stats": map[string]any{
			"uploadedBlobs": receipt.UploadedBlobs,
			"reusedBlobs":   receipt.ReusedBlobs,
			"totalBytes":    receipt.TotalBytes,
		},
	}
	if expiresStr != "" {
		structured["expiresAt"] = expiresStr
	}
	return toolOK(b.String(), structured)
}

func (s *Server) toolList(ctx context.Context, raw json.RawMessage) *CallToolResult {
	var in struct {
		Query  string `json:"query"`
		Folder string `json:"folder"`
		Tag    string `json:"tag"`
		Status string `json:"status"`
		Limit  int    `json:"limit"`
		Cursor string `json:"cursor"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return toolError("ERR_INVALID_REQUEST", "invalid arguments for devsite_list: "+err.Error(), false, "")
	}
	if in.Limit <= 0 {
		in.Limit = 20
	}
	if in.Limit > 50 {
		in.Limit = 50
	}
	offset := 0
	if strings.TrimSpace(in.Cursor) != "" {
		if v, err := strconv.Atoi(strings.TrimSpace(in.Cursor)); err == nil && v >= 0 {
			offset = v
		}
	}

	client, resolved, err := s.resolveRemoteClient("")
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	resp, err := client.ListProjectsFiltered(ctx, publisher.ListProjectsFilter{
		Query:  strings.TrimSpace(in.Query),
		Folder: strings.TrimSpace(in.Folder),
		Tag:    strings.TrimSpace(in.Tag),
		Status: strings.TrimSpace(in.Status),
		Limit:  in.Limit,
		Offset: offset,
	})
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	items := make([]map[string]any, 0, len(resp.Items))
	var b strings.Builder
	fmt.Fprintf(&b, "远端 %s 共 %d 个原型项目（本页 %d 条）：\n", resolved.BaseURL, resp.Total, len(resp.Items))
	for _, p := range resp.Items {
		item := formatProjectSummary(resolved.BaseURL, p)
		items = append(items, item)
		meta := ""
		if p.DemandStatus != "" {
			meta += ", " + string(p.DemandStatus)
		}
		if p.Folder != "" {
			meta += ", folder=" + p.Folder
		}
		fmt.Fprintf(&b, "- `%s` (v%d, %s%s) -> %s\n", p.Slug, p.ActiveVersionNum, p.AccessMode, meta, item["previewUrl"])
	}

	nextCursor := ""
	if offset+len(resp.Items) < resp.Total {
		nextCursor = strconv.Itoa(offset + len(resp.Items))
	}

	structured := map[string]any{
		"items":      items,
		"nextCursor": nextCursor,
		"total":      resp.Total,
	}
	if len(resp.Folders) > 0 {
		structured["folders"] = resp.Folders
	}
	if len(resp.Tags) > 0 {
		structured["tags"] = resp.Tags
	}

	return toolOK(strings.TrimSpace(b.String()), structured)
}

func (s *Server) toolGetInfo(ctx context.Context, raw json.RawMessage) *CallToolResult {
	var in struct {
		ProjectSlug  string `json:"projectSlug"`
		VersionLimit int    `json:"versionLimit"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return toolError("ERR_INVALID_REQUEST", "invalid arguments for devsite_get_info: "+err.Error(), false, "")
	}
	if in.VersionLimit <= 0 {
		in.VersionLimit = 10
	}
	if in.VersionLimit > 30 {
		in.VersionLimit = 30
	}

	slug := strings.TrimSpace(in.ProjectSlug)
	wsRemote := ""
	if wsCfg, _, err := config.LoadWorkspaceConfigOptional(s.opts.WorkspaceDir); err == nil && wsCfg != nil {
		wsRemote = wsCfg.Remote
		if slug == "" {
			slug = wsCfg.ProjectSlug
		}
	}
	if slug == "" {
		return toolError("ERR_CONFIG_MISSING", "未提供 projectSlug，且当前工作区不存在 .devsite.json", false, "请传入 projectSlug 或在项目根目录初始化 .devsite.json")
	}

	client, resolved, err := s.resolveRemoteClient(wsRemote)
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	detail, err := client.GetProject(ctx, slug)
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	verResp, err := client.ListVersions(ctx, slug)
	if err != nil {
		return s.toolErrorFromErr(err)
	}
	shareResp, _ := client.ListShares(ctx, slug)

	versions := formatVersionSummaries(resolved.BaseURL, detail.Slug, verResp.Items, in.VersionLimit)
	shares := formatShareSummaries(resolved.BaseURL, shareResp)
	projObj := formatProjectSummary(resolved.BaseURL, detail.ProjectItem)

	var b strings.Builder
	fmt.Fprintf(&b, "项目 **%s** (`%s`)\n", detail.Name, detail.Slug)
	fmt.Fprintf(&b, "- 活跃版本: v%d · 策略: %s\n", detail.ActiveVersionNum, detail.AccessMode)
	fmt.Fprintf(&b, "- 预览地址: %s\n", projObj["previewUrl"])
	fmt.Fprintf(&b, "- 历史版本数: %d · 分享短链数: %d", len(versions), len(shares))

	return toolOK(b.String(), map[string]any{
		"project":    projObj,
		"versions":   versions,
		"shareLinks": shares,
	})
}

func (s *Server) toolOpenPanel(ctx context.Context, raw json.RawMessage) *CallToolResult {
	var in struct {
		ProjectSlug string `json:"projectSlug"`
		Dir         string `json:"dir"`
		Tab         string `json:"tab"`
	}
	// Empty {} or omitted arguments MUST always succeed.
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &in)
	}

	st := s.state.Load()
	tab := normalizeTab(in.Tab)
	if strings.TrimSpace(in.Tab) == "" && st.UIPrefs.ActiveTab != "" {
		tab = normalizeTab(st.UIPrefs.ActiveTab)
	}

	wsInfo := s.inspectWorkspace(ctx)
	slug := strings.TrimSpace(in.ProjectSlug)
	if slug == "" {
		if wsSlug, _ := wsInfo["projectSlug"].(string); wsSlug != "" {
			slug = wsSlug
		} else if st.UIPrefs.LastProjectSlug != "" {
			slug = st.UIPrefs.LastProjectSlug
		}
	}

	// If caller provided a specific directory/file, remember it and focus the matching prototype ID.
	preferredProtoID := ""
	if strings.TrimSpace(in.Dir) != "" {
		absDir := s.resolveDir(in.Dir)
		s.rememberFocusTarget(absDir)
		preferredProtoID = ComputeProtoID(absDir)
	}

	snapshot := s.buildBootstrapSnapshot(ctx, slug, tab, wsInfo, st)
	if preferredProtoID != "" {
		snapshot = s.applyActivePrototype(ctx, snapshot, preferredProtoID, st)
		if activeID, _ := snapshot["activeProtoId"].(string); activeID == preferredProtoID {
			_, _ = s.state.Update(func(u *PluginState) {
				u.LastProtoID = preferredProtoID
			})
		}
	}
	authed, _ := snapshot["authenticated"].(bool)

	var msg string
	if !authed {
		msg = "已打开 DevSite 预览面板（可直接预览本地原型；点击发布时在面板内输入服务端地址连接即可）。"
	} else if activeProto, ok := snapshot["activeProto"].(map[string]any); ok {
		msg = fmt.Sprintf("已打开 DevSite 预览面板（当前原型：%s）。", activeProto["title"])
	} else if active, ok := snapshot["activeProject"].(map[string]any); ok {
		msg = fmt.Sprintf("已打开 DevSite 面板（当前项目：%s，v%v）。", active["projectSlug"], active["activeVersion"])
	} else {
		msg = "已打开 DevSite 预览面板。"
	}
	return toolOK(msg, snapshot)
}

func (s *Server) toolUpdateAccess(ctx context.Context, raw json.RawMessage) *CallToolResult {
	var in struct {
		ProjectSlug       string `json:"projectSlug"`
		Access            string `json:"access"`
		Password          string `json:"password"`
		TTL               string `json:"ttl"`
		CreateShareLink   bool   `json:"createShareLink"`
		RevokeShareLinkID string `json:"revokeShareLinkId"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return toolError("ERR_INVALID_REQUEST", "invalid arguments for devsite_update_access: "+err.Error(), false, "")
	}
	slug := strings.TrimSpace(in.ProjectSlug)
	if slug == "" {
		return toolError("ERR_VALIDATION", "projectSlug is required", false, "")
	}

	client, resolved, err := s.resolveRemoteClient("")
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	var updatedProject *publisher.ProjectItem
	if strings.TrimSpace(in.Access) != "" || strings.TrimSpace(in.Password) != "" || strings.TrimSpace(in.TTL) != "" {
		req := publisher.UpdateProjectRequest{}
		if strings.TrimSpace(in.Access) != "" {
			am := domain.AccessMode(strings.TrimSpace(in.Access))
			if err := domain.ValidateAccessMode(am); err != nil {
				return s.toolErrorFromErr(err)
			}
			req.AccessMode = &am
		}
		if in.Password != "" {
			p := in.Password
			req.Password = &p
		}
		if strings.TrimSpace(in.TTL) != "" {
			t := strings.TrimSpace(in.TTL)
			req.TTL = &t
		}
		updatedProject, err = client.UpdateProject(ctx, slug, req)
		if err != nil {
			return s.toolErrorFromErr(err)
		}
	}

	var createdShare *publisher.ShareItem
	if in.CreateShareLink {
		shareReq := publisher.CreateShareRequest{
			TTL: strings.TrimSpace(in.TTL),
		}
		if strings.TrimSpace(in.Access) != "" {
			shareReq.AccessMode = domain.AccessMode(strings.TrimSpace(in.Access))
		}
		if in.Password != "" {
			shareReq.Password = in.Password
		}
		createdShare, err = client.CreateShare(ctx, slug, shareReq)
		if err != nil {
			return s.toolErrorFromErr(err)
		}
	}

	revokedID := strings.TrimSpace(in.RevokeShareLinkID)
	if revokedID != "" {
		if err := client.RevokeShare(ctx, slug, revokedID); err != nil && !domain.IsCode(err, domain.ErrShareNotFound) {
			return s.toolErrorFromErr(err)
		}
	}

	if updatedProject == nil {
		if detail, err := client.GetProject(ctx, slug); err == nil && detail != nil {
			p := detail.ProjectItem
			updatedProject = &p
		}
	}

	result := map[string]any{
		"projectSlug": slug,
	}
	var notes []string
	if updatedProject != nil {
		result["access"] = string(updatedProject.AccessMode)
		if updatedProject.ExpiresAt != nil {
			result["expiresAt"] = updatedProject.ExpiresAt.UTC().Format(time.RFC3339)
		}
		notes = append(notes, fmt.Sprintf("访问策略=%s", updatedProject.AccessMode))
	}
	if createdShare != nil {
		shareURL := createdShare.ShareURL
		if shareURL == "" && createdShare.Token != "" {
			shareURL = resolved.BaseURL + "/l/" + createdShare.Token
		}
		shareMap := map[string]any{
			"id":       createdShare.ID,
			"shareUrl": shareURL,
			"access":   string(createdShare.AccessMode),
			"revoked":  createdShare.RevokedAt != nil,
		}
		if createdShare.ExpiresAt != nil {
			shareMap["expiresAt"] = createdShare.ExpiresAt.UTC().Format(time.RFC3339)
		}
		result["shareLink"] = shareMap
		notes = append(notes, fmt.Sprintf("已创建分享短链 %s", shareURL))
	}
	if revokedID != "" {
		result["revokedShareLinkId"] = revokedID
		notes = append(notes, fmt.Sprintf("已吊销短链 %s", revokedID))
	}
	if len(notes) == 0 {
		notes = append(notes, "无字段变更")
	}

	return toolOK(fmt.Sprintf("项目 `%s` 更新完成：%s。", slug, strings.Join(notes, "；")), result)
}

func (s *Server) toolRollback(ctx context.Context, raw json.RawMessage) *CallToolResult {
	var in struct {
		ProjectSlug   string `json:"projectSlug"`
		TargetVersion int    `json:"targetVersion"`
		Reason        string `json:"reason"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return toolError("ERR_INVALID_REQUEST", "invalid arguments for devsite_rollback: "+err.Error(), false, "")
	}
	slug := strings.TrimSpace(in.ProjectSlug)
	if slug == "" || in.TargetVersion < 1 {
		return toolError("ERR_VALIDATION", "projectSlug and targetVersion (>= 1) are required", false, "")
	}

	client, resolved, err := s.resolveRemoteClient("")
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	// Idempotent check if already on targetVersion.
	if detail, err := client.GetProject(ctx, slug); err == nil && detail != nil && detail.ActiveVersionNum == in.TargetVersion {
		previewURL := detail.LatestURL
		if previewURL == "" {
			previewURL = resolved.BaseURL + "/s/" + slug + "/"
		}
		return toolOK(
			fmt.Sprintf("项目 `%s` 当前已处于 v%d，无需重复回滚。", slug, in.TargetVersion),
			map[string]any{
				"projectSlug":     slug,
				"previousVersion": detail.ActiveVersionNum,
				"activeVersion":   detail.ActiveVersionNum,
				"previewUrl":      previewURL,
				"noop":            true,
			},
		)
	}

	resp, err := client.RollbackVersion(ctx, slug, in.TargetVersion)
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	previewURL := resp.LatestURL
	if previewURL == "" {
		previewURL = resolved.BaseURL + "/s/" + slug + "/"
	}

	return toolOK(
		fmt.Sprintf("已将项目 `%s` 从 v%d 回滚至 v%d，在线预览：%s", slug, resp.PreviousVersionNum, resp.ActiveVersionNum, previewURL),
		map[string]any{
			"projectSlug":     slug,
			"previousVersion": resp.PreviousVersionNum,
			"activeVersion":   resp.ActiveVersionNum,
			"previewUrl":      previewURL,
			"noop":            false,
		},
	)
}

func (s *Server) toolDelete(ctx context.Context, raw json.RawMessage) *CallToolResult {
	var in struct {
		ProjectSlug string `json:"projectSlug"`
		Version     *int   `json:"version"`
		ConfirmSlug string `json:"confirmSlug"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return toolError("ERR_INVALID_REQUEST", "invalid arguments for devsite_delete: "+err.Error(), false, "")
	}
	slug := strings.TrimSpace(in.ProjectSlug)
	confirm := strings.TrimSpace(in.ConfirmSlug)
	if slug == "" || confirm == "" {
		return toolError("ERR_VALIDATION", "projectSlug and confirmSlug are required", false, "")
	}
	if slug != confirm {
		return toolError("ERR_CONFIRMATION_MISMATCH", fmt.Sprintf("confirmSlug (%q) does not match projectSlug (%q)", confirm, slug), false, "请传入与 projectSlug 完全一致的 confirmSlug 以确认删除")
	}

	client, _, err := s.resolveRemoteClient("")
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	if in.Version != nil && *in.Version > 0 {
		if err := client.DeleteVersion(ctx, slug, *in.Version, false); err != nil {
			return s.toolErrorFromErr(err)
		}
		return toolOK(
			fmt.Sprintf("已删除项目 `%s` 的历史版本 v%d。", slug, *in.Version),
			map[string]any{
				"projectSlug":  slug,
				"deletedScope": "version",
				"version":      *in.Version,
			},
		)
	}

	if err := client.DeleteProject(ctx, slug); err != nil {
		return s.toolErrorFromErr(err)
	}
	return toolOK(
		fmt.Sprintf("已永久删除项目 `%s` 及其所有版本与分享链。", slug),
		map[string]any{
			"projectSlug":  slug,
			"deletedScope": "project",
		},
	)
}

func (s *Server) toolLocalPreview(ctx context.Context, raw json.RawMessage) *CallToolResult {
	var in struct {
		Action string `json:"action"`
		Dir    string `json:"dir"`
		Port   int    `json:"port"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return toolError("ERR_INVALID_REQUEST", "invalid arguments for devsite_local_preview: "+err.Error(), false, "")
	}

	action := strings.ToLower(strings.TrimSpace(in.Action))
	dir := ""
	if strings.TrimSpace(in.Dir) != "" {
		dir = s.resolveDir(in.Dir)
	} else if action == "start" {
		dir = s.opts.WorkspaceDir
	}

	var (
		status *LocalPreviewStatus
		err    error
	)
	switch action {
	case "status":
		status, err = s.localPreview.Status(ctx, dir)
	case "start":
		status, err = s.localPreview.Start(ctx, dir, in.Port)
	case "stop":
		status, err = s.localPreview.Stop(ctx)
	default:
		return toolError("ERR_VALIDATION", "action must be one of: start, stop, status", false, "")
	}
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	var text string
	if status.Running {
		text = fmt.Sprintf("本地热重载预览运行中：%s (PID %d)", status.URL, status.PID)
	} else {
		text = "本地热重载预览当前未运行。"
	}
	return toolOK(text, status)
}

func (s *Server) toolListComments(ctx context.Context, raw json.RawMessage) *CallToolResult {
	var in struct {
		ProjectSlug      string `json:"projectSlug"`
		Version          int    `json:"version"`
		VersionNum       int    `json:"versionNum"`
		PagePath         string `json:"pagePath"`
		Kind             string `json:"kind"`
		Category         string `json:"category"`
		IncludeInherited *bool  `json:"includeInherited"`
		Status           string `json:"status"`
		Limit            int    `json:"limit"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return toolError("ERR_INVALID_REQUEST", "invalid arguments for devsite_list_comments: "+err.Error(), false, "")
	}
	slug := strings.TrimSpace(in.ProjectSlug)
	if slug == "" {
		return toolError("ERR_VALIDATION", "projectSlug is required", false, "")
	}

	verNum := in.Version
	if verNum <= 0 {
		verNum = in.VersionNum
	}
	limit := in.Limit
	if limit <= 0 {
		limit = 30
	}
	if limit > 100 {
		limit = 100
	}

	status := strings.ToLower(strings.TrimSpace(in.Status))
	if status == "" {
		status = "open"
	}
	var resolvedFilter *bool
	switch status {
	case "open":
		f := false
		resolvedFilter = &f
	case "resolved":
		t := true
		resolvedFilter = &t
	case "all":
		resolvedFilter = nil
	default:
		return toolError("ERR_VALIDATION", "status must be one of: open, resolved, all", false, "")
	}

	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if kind != "" && kind != "all" && kind != "spec" && kind != "review" {
		return toolError("ERR_VALIDATION", "kind must be one of: spec, review, all", false, "")
	}

	includeInherited := true
	if in.IncludeInherited != nil {
		includeInherited = *in.IncludeInherited
	}

	client, _, err := s.resolveRemoteClient("")
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	resp, err := client.ListComments(ctx, slug, publisher.ListCommentsQuery{
		VersionNum:       verNum,
		PagePath:         strings.TrimSpace(in.PagePath),
		Kind:             kind,
		Category:         strings.TrimSpace(in.Category),
		Status:           status,
		Resolved:         resolvedFilter,
		IncludeInherited: &includeInherited,
		Limit:            limit,
	})
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	comments := formatCommentItems(resp.Items)
	var b strings.Builder
	fmt.Fprintf(&b, "项目 `%s` 评论列表（筛选=%s，共 %d 条）：\n", slug, status, len(comments))
	for _, c := range comments {
		stateLabel := "待处理"
		if r, _ := c["resolved"].(bool); r {
			stateLabel = "已解决"
		}
		tag := ""
		if k, _ := c["kind"].(string); k == "spec" {
			pin, _ := c["pinNumber"].(int)
			if pin > 0 {
				tag = fmt.Sprintf(" [SPEC #%d]", pin)
			} else {
				tag = " [SPEC]"
			}
		}
		coord := ""
		if ax, okX := c["anchorX"].(float64); okX {
			if ay, okY := c["anchorY"].(float64); okY {
				coord = fmt.Sprintf(" (%.2f, %.2f)", ax, ay)
			}
		}
		fmt.Fprintf(&b, "- [%s]%s %s @ %s%s: %s\n", stateLabel, tag, c["author"], c["pagePath"], coord, c["body"])
	}

	return toolOK(strings.TrimSpace(b.String()), map[string]any{
		"projectSlug": slug,
		"status":      status,
		"kind":        kind,
		"total":       resp.Total,
		"comments":    comments,
	})
}

func (s *Server) inspectWorkspace(ctx context.Context) map[string]any {
	dir := s.opts.WorkspaceDir
	info := map[string]any{
		"dir":       dir,
		"hasConfig": false,
	}
	if dir != "" {
		cfgPath := config.WorkspacePath(dir)
		if _, err := os.Stat(cfgPath); err == nil {
			info["hasConfig"] = true
			info["configPath"] = filepath.ToSlash(cfgPath)
			if wsCfg, _, err := config.LoadWorkspaceConfig(dir); err == nil && wsCfg != nil {
				if wsCfg.ProjectSlug != "" {
					info["projectSlug"] = wsCfg.ProjectSlug
				}
				if wsCfg.Entry != "" {
					info["entry"] = wsCfg.Entry
				}
				if wsCfg.Remote != "" {
					info["remote"] = wsCfg.Remote
				}
			}
		}
		if lp, err := s.localPreview.Status(ctx, dir); err == nil && lp != nil {
			info["localPreviewRunning"] = lp.Running
			if lp.URL != "" {
				info["localPreviewUrl"] = lp.URL
			}
		}
	}
	return info
}

func formatProjectSummary(baseURL string, p publisher.ProjectItem) map[string]any {
	previewURL := p.LatestURL
	if previewURL == "" {
		previewURL = baseURL + "/s/" + p.Slug + "/"
	}
	m := map[string]any{
		"projectSlug":   p.Slug,
		"title":         p.Name,
		"activeVersion": p.ActiveVersionNum,
		"access":        string(p.AccessMode),
		"defaultAccess": string(p.AccessMode),
		"previewUrl":    previewURL,
		"adminUrl":      baseURL + "/admin/projects/" + p.Slug,
		"updatedAt":     p.UpdatedAt.UTC().Format(time.RFC3339),
	}
	if p.Folder != "" {
		m["folder"] = p.Folder
	}
	if len(p.Tags) > 0 {
		m["tags"] = p.Tags
	}
	if p.DemandStatus != "" {
		m["demandStatus"] = string(p.DemandStatus)
	}
	if strings.TrimSpace(p.SpecMarkdown) != "" {
		m["hasSpec"] = true
	}
	if p.ActiveVersionNum > 0 {
		m["versionUrl"] = fmt.Sprintf("%s/s/%s/v/%d/", baseURL, p.Slug, p.ActiveVersionNum)
	}
	if p.ExpiresAt != nil {
		m["expiresAt"] = p.ExpiresAt.UTC().Format(time.RFC3339)
	}
	return m
}

func formatVersionSummaries(baseURL, slug string, items []publisher.VersionItem, limit int) []map[string]any {
	if limit > 0 && len(items) > limit {
		items = items[:limit]
	}
	out := make([]map[string]any, 0, len(items))
	for _, v := range items {
		out = append(out, map[string]any{
			"version":    v.VersionNum,
			"note":       v.Changelog,
			"changelog":  v.Changelog,
			"label":      v.Label,
			"fileCount":  v.FileCount,
			"totalBytes": v.TotalBytes,
			"isActive":   v.IsActive,
			"createdAt":  v.CreatedAt.UTC().Format(time.RFC3339),
			"versionUrl": fmt.Sprintf("%s/s/%s/v/%d/", baseURL, slug, v.VersionNum),
		})
	}
	return out
}

func formatShareSummaries(baseURL string, resp *publisher.ListSharesResponse) []map[string]any {
	if resp == nil {
		return []map[string]any{}
	}
	out := make([]map[string]any, 0, len(resp.Items))
	for _, sh := range resp.Items {
		shareURL := sh.ShareURL
		if shareURL == "" && sh.Token != "" {
			shareURL = baseURL + "/l/" + sh.Token
		}
		item := map[string]any{
			"id":       sh.ID,
			"shareUrl": shareURL,
			"access":   string(sh.AccessMode),
			"revoked":  sh.RevokedAt != nil,
		}
		if sh.ExpiresAt != nil {
			item["expiresAt"] = sh.ExpiresAt.UTC().Format(time.RFC3339)
		}
		out = append(out, item)
	}
	return out
}

func formatCommentItems(items []publisher.CommentItem) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, c := range items {
		m := map[string]any{
			"id":         c.ID,
			"author":     c.AuthorName,
			"pagePath":   c.PagePath,
			"body":       c.Body,
			"resolved":   c.Resolved,
			"persistent": c.Persistent,
			"pinNumber":  c.PinNumber,
			"createdAt":  c.CreatedAt.UTC().Format(time.RFC3339),
		}
		if c.Kind != "" {
			m["kind"] = string(c.Kind)
		}
		if c.Category != "" {
			m["category"] = string(c.Category)
		}
		if c.AuthorRole != "" {
			m["authorRole"] = string(c.AuthorRole)
		}
		if c.ParentID != nil && *c.ParentID != "" {
			m["parentId"] = *c.ParentID
		}
		if c.AnchorLabel != "" {
			m["anchorLabel"] = c.AnchorLabel
		}
		if !c.UpdatedAt.IsZero() {
			m["updatedAt"] = c.UpdatedAt.UTC().Format(time.RFC3339)
		}
		if c.VersionNum > 0 {
			m["version"] = c.VersionNum
		}
		if c.AnchorX != nil {
			m["anchorX"] = *c.AnchorX
		}
		if c.AnchorY != nil {
			m["anchorY"] = *c.AnchorY
		}
		if c.AnchorW != nil {
			m["anchorW"] = *c.AnchorW
		}
		if c.AnchorH != nil {
			m["anchorH"] = *c.AnchorH
		}
		out = append(out, m)
	}
	return out
}

func normalizeTab(tab string) string {
	switch strings.ToLower(strings.TrimSpace(tab)) {
	case "versions", "access", "comments":
		return strings.ToLower(strings.TrimSpace(tab))
	default:
		return "overview"
	}
}
