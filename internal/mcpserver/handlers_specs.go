package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/devsite/devsite/internal/config"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/safepath"
	"github.com/devsite/devsite/internal/publisher"
)

// resolveProjectTarget parses either a pasted DevSite URL or plain slug (falling back to workspace .devsite.json)
// and resolves the matching authenticated remote client.
func (s *Server) resolveProjectTarget(rawSlug, rawURL string, explicitVersion int) (*publisher.Client, *config.ResolvedRemote, string, int, error) {
	var remoteHint, slug string
	urlVer := 0

	if strings.TrimSpace(rawURL) != "" {
		rURL, sSlug, vNum, isURL := publisher.ParseDevSiteURL(rawURL)
		if isURL {
			remoteHint = rURL
		}
		if sSlug != "" {
			slug = sSlug
		}
		if vNum > 0 {
			urlVer = vNum
		}
	}
	if strings.TrimSpace(rawSlug) != "" {
		rURL, sSlug, vNum, isURL := publisher.ParseDevSiteURL(rawSlug)
		if isURL {
			if remoteHint == "" {
				remoteHint = rURL
			}
			if slug == "" && sSlug != "" {
				slug = sSlug
			}
			if urlVer == 0 && vNum > 0 {
				urlVer = vNum
			}
		} else if slug == "" {
			slug = sSlug
		}
	}

	if wsCfg, _, err := config.LoadWorkspaceConfigOptional(s.opts.WorkspaceDir); err == nil && wsCfg != nil {
		if slug == "" {
			slug = wsCfg.ProjectSlug
		}
		if remoteHint == "" {
			remoteHint = wsCfg.Remote
		}
	}

	if strings.TrimSpace(slug) == "" {
		return nil, nil, "", 0, domain.NewError(domain.ErrInvalidRequest, "未提供 projectSlug 或有效的 DevSite URL，且当前工作区不存在 .devsite.json")
	}

	verNum := explicitVersion
	if verNum <= 0 {
		verNum = urlVer
	}

	client, resolved, err := s.resolveRemoteClient(remoteHint)
	if err != nil {
		return nil, nil, "", 0, err
	}
	return client, resolved, slug, verNum, nil
}

func (s *Server) toolGetSpec(ctx context.Context, raw json.RawMessage) *CallToolResult {
	var in struct {
		ProjectSlug string `json:"projectSlug"`
		URL         string `json:"url"`
		Version     int    `json:"version"`
		Format      string `json:"format"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return toolError("ERR_INVALID_REQUEST", "invalid arguments for devsite_get_spec: "+err.Error(), false, "")
	}

	client, resolved, slug, verNum, err := s.resolveProjectTarget(in.ProjectSlug, in.URL, in.Version)
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	format := strings.ToLower(strings.TrimSpace(in.Format))
	if format == "" {
		format = "summary"
	}

	brief, err := client.GetSpecBrief(ctx, slug, verNum)
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	if format == "markdown" {
		md := brief.Markdown
		if strings.TrimSpace(md) == "" {
			if rawMD, mdErr := client.GetSpecBriefMarkdown(ctx, slug, verNum); mdErr == nil {
				md = rawMD
			}
		}
		return toolOK(md, map[string]any{
			"projectSlug":  brief.ProjectSlug,
			"projectName":  brief.ProjectName,
			"version":      brief.VersionNum,
			"demandStatus": brief.DemandStatus,
			"folder":       brief.Folder,
			"tags":         brief.Tags,
			"totalSpecs":   brief.TotalSpecs,
			"totalReviews": brief.TotalReviews,
			"format":       "markdown",
			"markdown":     md,
			"remoteHost":   resolved.BaseURL,
		})
	}

	var b strings.Builder
	fmt.Fprintf(&b, "# 需求简报：%s (`%s`)\n", brief.ProjectName, brief.ProjectSlug)
	fmt.Fprintf(&b, "- 版本: v%d", brief.VersionNum)
	if brief.VersionLabel != "" {
		fmt.Fprintf(&b, " (%s)", brief.VersionLabel)
	}
	fmt.Fprintf(&b, " · 状态: `%s`", brief.DemandStatus)
	if brief.Folder != "" {
		fmt.Fprintf(&b, " · 分组: %s", brief.Folder)
	}
	fmt.Fprintf(&b, "\n- 页面数: %d · 规格批注(spec): %d · 评审讨论(review): %d\n", len(brief.Pages), brief.TotalSpecs, brief.TotalReviews)
	if strings.TrimSpace(brief.ProjectPRD) != "" {
		fmt.Fprintf(&b, "\n## 项目级 PRD\n%s\n", strings.TrimSpace(brief.ProjectPRD))
	}
	for _, pg := range brief.Pages {
		title := pg.Title
		if title == "" {
			title = pg.PagePath
		}
		fmt.Fprintf(&b, "\n## 页面：%s (`%s`)\n", title, pg.PagePath)
		if strings.TrimSpace(pg.OnlineSpec) != "" {
			fmt.Fprintf(&b, "%s\n", strings.TrimSpace(pg.OnlineSpec))
		}
		for _, pin := range pg.SpecPins {
			label := ""
			if pin.AnchorLabel != "" {
				label = " [" + pin.AnchorLabel + "]"
			}
			fmt.Fprintf(&b, "- SPEC #%d%s (%s): %s\n", pin.PinNumber, label, pin.Category, pin.Body)
		}
		for _, rev := range pg.ReviewThreads {
			if !rev.Resolved {
				fmt.Fprintf(&b, "- [待处理 REVIEW] %s: %s\n", rev.AuthorName, rev.Body)
			}
		}
	}

	return toolOK(strings.TrimSpace(b.String()), map[string]any{
		"projectSlug":  brief.ProjectSlug,
		"projectName":  brief.ProjectName,
		"version":      brief.VersionNum,
		"versionLabel": brief.VersionLabel,
		"demandStatus": brief.DemandStatus,
		"folder":       brief.Folder,
		"tags":         brief.Tags,
		"projectPrd":   brief.ProjectPRD,
		"pages":        brief.Pages,
		"designTokens": brief.DesignTokens,
		"totalSpecs":   brief.TotalSpecs,
		"totalReviews": brief.TotalReviews,
		"markdown":     brief.Markdown,
		"remoteHost":   resolved.BaseURL,
	})
}

func (s *Server) toolReadPage(ctx context.Context, raw json.RawMessage) *CallToolResult {
	var in struct {
		ProjectSlug   string `json:"projectSlug"`
		URL           string `json:"url"`
		PagePath      string `json:"pagePath"`
		Version       int    `json:"version"`
		IncludeSource *bool  `json:"includeSource"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return toolError("ERR_INVALID_REQUEST", "invalid arguments for devsite_read_page: "+err.Error(), false, "")
	}
	pagePath := strings.TrimSpace(in.PagePath)
	if pagePath == "" {
		return toolError("ERR_VALIDATION", "pagePath is required", false, "")
	}
	includeSource := true
	if in.IncludeSource != nil {
		includeSource = *in.IncludeSource
	}

	client, _, slug, verNum, err := s.resolveProjectTarget(in.ProjectSlug, in.URL, in.Version)
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	insp, err := client.InspectPage(ctx, slug, pagePath, verNum, includeSource)
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "页面 `%s`（%s，%d bytes）\n", insp.RelPath, insp.Title, insp.SourceSize)
	if len(insp.Headings) > 0 {
		fmt.Fprintf(&b, "- 标题层级: %d 个\n", len(insp.Headings))
		for i, h := range insp.Headings {
			if i >= 10 {
				break
			}
			fmt.Fprintf(&b, "  - H%d: %s\n", h.Level, h.Text)
		}
	}
	if len(insp.Forms) > 0 {
		fmt.Fprintf(&b, "- 表单控件: %d 个\n", len(insp.Forms))
	}
	if len(insp.Buttons) > 0 {
		fmt.Fprintf(&b, "- 按钮: %s\n", strings.Join(insp.Buttons, ", "))
	}
	if len(insp.Links) > 0 {
		fmt.Fprintf(&b, "- 链接数: %d\n", len(insp.Links))
	}
	if strings.TrimSpace(insp.TextSummary) != "" {
		fmt.Fprintf(&b, "\n文本摘要：\n%s", strings.TrimSpace(insp.TextSummary))
	}

	return toolOK(strings.TrimSpace(b.String()), insp)
}

func (s *Server) toolDiffVersions(ctx context.Context, raw json.RawMessage) *CallToolResult {
	var in struct {
		ProjectSlug string `json:"projectSlug"`
		URL         string `json:"url"`
		FromVersion int    `json:"fromVersion"`
		ToVersion   int    `json:"toVersion"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return toolError("ERR_INVALID_REQUEST", "invalid arguments for devsite_diff_versions: "+err.Error(), false, "")
	}

	client, _, slug, urlVer, err := s.resolveProjectTarget(in.ProjectSlug, in.URL, in.ToVersion)
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	diff, err := client.DiffVersions(ctx, slug, in.FromVersion, urlVer)
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "项目 `%s` 版本对比：v%d → v%d\n", slug, diff.FromVersionNum, diff.ToVersionNum)
	fmt.Fprintf(&b, "- 文件变更: 新增 %d / 修改 %d / 删除 %d / 未变 %d\n",
		diff.Summary.Added, diff.Summary.Modified, diff.Summary.Removed, diff.Summary.Unchanged)
	fmt.Fprintf(&b, "- 批注变更: SPEC(+%d / 已解决%d / -%d) · REVIEW(+%d / 已解决%d / -%d)\n",
		diff.Comments.AddedSpecs, diff.Comments.ResolvedSpecs, diff.Comments.RemovedSpecs,
		diff.Comments.AddedReviews, diff.Comments.ResolvedReviews, diff.Comments.RemovedReviews)
	for _, f := range diff.Files {
		if f.Status == "unchanged" {
			continue
		}
		fmt.Fprintf(&b, "- [%s] `%s` (%s)\n", f.Status, f.RelPath, f.Role)
	}

	return toolOK(strings.TrimSpace(b.String()), diff)
}

func (s *Server) toolPull(ctx context.Context, raw json.RawMessage) *CallToolResult {
	var in struct {
		ProjectSlug string `json:"projectSlug"`
		URL         string `json:"url"`
		Version     int    `json:"version"`
		OutDir      string `json:"outDir"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return toolError("ERR_INVALID_REQUEST", "invalid arguments for devsite_pull: "+err.Error(), false, "")
	}

	client, _, slug, verNum, err := s.resolveProjectTarget(in.ProjectSlug, in.URL, in.Version)
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	outDir := strings.TrimSpace(in.OutDir)
	if outDir == "" {
		cleanSlug, err := safepath.CleanRelPath(slug)
		if err != nil {
			return s.toolErrorFromErr(err)
		}
		base := s.opts.WorkspaceDir
		if base == "" {
			base = "."
		}
		outDir = filepath.Join(base, ".devsite-ref", filepath.FromSlash(cleanSlug))
	} else {
		outDir = s.resolveDir(outDir)
	}

	res, err := publisher.PullVersion(ctx, client, slug, verNum, outDir)
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	var b strings.Builder
	fmt.Fprintf(&b, "已拉取 `%s` v%d 到 `%s`（写入 %d 个文件，%d B）", res.ProjectSlug, res.VersionNum, res.OutDir, res.FilesWritten, res.TotalBytes)
	if res.SpecFile != "" {
		fmt.Fprintf(&b, "\n- 需求简报: `%s`", res.SpecFile)
	}
	if len(res.Warnings) > 0 {
		fmt.Fprintf(&b, "\n- 警告: %s", strings.Join(res.Warnings, "; "))
	}
	return toolOK(b.String(), res)
}

func (s *Server) toolAnnotate(ctx context.Context, raw json.RawMessage) *CallToolResult {
	var in struct {
		ProjectSlug  string   `json:"projectSlug"`
		URL          string   `json:"url"`
		Action       string   `json:"action"`
		Version      int      `json:"version"`
		PagePath     string   `json:"pagePath"`
		Title        string   `json:"title"`
		Kind         string   `json:"kind"`
		Category     string   `json:"category"`
		AnchorLabel  string   `json:"anchorLabel"`
		AnchorX      *float64 `json:"anchorX"`
		AnchorY      *float64 `json:"anchorY"`
		AnchorW      *float64 `json:"anchorW"`
		AnchorH      *float64 `json:"anchorH"`
		Body         string   `json:"body"`
		ParentID     string   `json:"parentId"`
		CommentID    string   `json:"commentId"`
		Resolved     *bool    `json:"resolved"`
		Persistent   *bool    `json:"persistent"`
		AuthorName   string   `json:"authorName"`
		AuthorRole   string   `json:"authorRole"`
		DemandStatus string   `json:"demandStatus"`
		SpecMarkdown string   `json:"specMarkdown"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		return toolError("ERR_INVALID_REQUEST", "invalid arguments for devsite_annotate: "+err.Error(), false, "")
	}

	action := strings.ToLower(strings.TrimSpace(in.Action))
	if action == "" {
		return toolError("ERR_VALIDATION", "action is required", false, "")
	}

	client, _, slug, verNum, err := s.resolveProjectTarget(in.ProjectSlug, in.URL, in.Version)
	if err != nil {
		return s.toolErrorFromErr(err)
	}

	authorName := strings.TrimSpace(in.AuthorName)
	if authorName == "" {
		authorName = "AGY Assistant"
	}
	authorRole := domain.AuthorRole(strings.ToLower(strings.TrimSpace(in.AuthorRole)))
	if authorRole == "" {
		authorRole = domain.AuthorRoleAI
	}

	switch action {
	case "create", "reply":
		pagePath := strings.TrimSpace(in.PagePath)
		if pagePath == "" {
			pagePath = "index.html"
		}
		body := strings.TrimSpace(in.Body)
		if body == "" {
			return toolError("ERR_VALIDATION", "body is required for create/reply", false, "")
		}
		req := publisher.CreateCommentRequest{
			PagePath:    pagePath,
			AuthorName:  authorName,
			AuthorRole:  authorRole,
			Body:        body,
			Kind:        domain.CommentKind(strings.ToLower(strings.TrimSpace(in.Kind))),
			Category:    domain.CommentCategory(strings.ToLower(strings.TrimSpace(in.Category))),
			AnchorX:     in.AnchorX,
			AnchorY:     in.AnchorY,
			AnchorW:     in.AnchorW,
			AnchorH:     in.AnchorH,
			AnchorLabel: strings.TrimSpace(in.AnchorLabel),
			Persistent:  in.Persistent,
		}
		if verNum > 0 {
			vn := verNum
			req.VersionNum = &vn
		}
		if action == "reply" {
			pid := strings.TrimSpace(in.ParentID)
			if pid == "" {
				return toolError("ERR_VALIDATION", "parentId is required for reply", false, "")
			}
			req.ParentID = &pid
		} else if strings.TrimSpace(in.ParentID) != "" {
			pid := strings.TrimSpace(in.ParentID)
			req.ParentID = &pid
		}
		created, err := client.CreateComment(ctx, slug, req)
		if err != nil {
			return s.toolErrorFromErr(err)
		}
		return toolOK(
			fmt.Sprintf("已在 `%s` 添加%s批注（#%d，%s）。", slug, created.Kind, created.PinNumber, created.ID),
			map[string]any{
				"projectSlug": slug,
				"action":      action,
				"comment":     formatCommentItems([]publisher.CommentItem{*created})[0],
			},
		)

	case "update":
		cid := strings.TrimSpace(in.CommentID)
		if cid == "" {
			return toolError("ERR_VALIDATION", "commentId is required for update", false, "")
		}
		req := publisher.UpdateCommentRequest{
			Resolved:    in.Resolved,
			AnchorX:     in.AnchorX,
			AnchorY:     in.AnchorY,
			AnchorW:     in.AnchorW,
			AnchorH:     in.AnchorH,
			Persistent:  in.Persistent,
		}
		if strings.TrimSpace(in.Body) != "" {
			b := strings.TrimSpace(in.Body)
			req.Body = &b
		}
		if strings.TrimSpace(in.Category) != "" {
			c := domain.CommentCategory(strings.ToLower(strings.TrimSpace(in.Category)))
			req.Category = &c
		}
		if strings.TrimSpace(in.AnchorLabel) != "" {
			l := strings.TrimSpace(in.AnchorLabel)
			req.AnchorLabel = &l
		}
		updated, err := client.UpdateCommentFields(ctx, slug, cid, req)
		if err != nil {
			return s.toolErrorFromErr(err)
		}
		return toolOK(
			fmt.Sprintf("已更新项目 `%s` 的批注 `%s`。", slug, cid),
			map[string]any{
				"projectSlug": slug,
				"action":      action,
				"comment":     formatCommentItems([]publisher.CommentItem{*updated})[0],
			},
		)

	case "upsert_page_spec":
		pagePath := strings.TrimSpace(in.PagePath)
		if pagePath == "" {
			return toolError("ERR_VALIDATION", "pagePath is required for upsert_page_spec", false, "")
		}
		spec, err := client.UpsertPageSpec(ctx, slug, publisher.UpsertPageSpecRequest{
			PagePath:     pagePath,
			Title:        strings.TrimSpace(in.Title),
			SpecMarkdown: in.SpecMarkdown,
		})
		if err != nil {
			return s.toolErrorFromErr(err)
		}
		return toolOK(
			fmt.Sprintf("已更新 `%s` 页面 `%s` 的在线 PRD。", slug, pagePath),
			map[string]any{
				"projectSlug": slug,
				"action":      action,
				"pageSpec":    spec,
			},
		)

	case "set_status":
		ds := domain.DemandStatus(strings.ToLower(strings.TrimSpace(in.DemandStatus)))
		if err := domain.ValidateDemandStatus(ds); err != nil {
			return s.toolErrorFromErr(err)
		}
		req := publisher.UpdateProjectRequest{DemandStatus: &ds}
		if strings.TrimSpace(in.SpecMarkdown) != "" {
			sm := in.SpecMarkdown
			req.SpecMarkdown = &sm
		}
		proj, err := client.UpdateProjectMeta(ctx, slug, req)
		if err != nil {
			return s.toolErrorFromErr(err)
		}
		return toolOK(
			fmt.Sprintf("已将项目 `%s` 需求状态更新为 `%s`。", slug, proj.DemandStatus),
			map[string]any{
				"projectSlug":  slug,
				"action":       action,
				"demandStatus": string(proj.DemandStatus),
			},
		)

	default:
		return toolError("ERR_VALIDATION", "action must be one of: create, reply, update, upsert_page_spec, set_status", false, "")
	}
}
