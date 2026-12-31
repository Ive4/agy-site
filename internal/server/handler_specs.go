package server

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"path"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/devsite/devsite/internal/analyzer"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/idgen"
	"github.com/devsite/devsite/internal/pkg/safepath"
	"github.com/devsite/devsite/internal/store"
)

const (
	maxTextFileBytes  = 512 * 1024 // 512 KiB
	maxCSSReadBytes   = 512 * 1024 // 512 KiB
	maxInspectBytes   = 2 << 20    // 2 MiB
	maxAssetsZipBytes = 64 << 20   // 64 MiB
	maxShippedDocs    = 20
	maxShippedDocSize = 256 * 1024
)

func (s *Server) readBlobBounded(ctx context.Context, sha string, limit int64) ([]byte, error) {
	rc, _, err := s.blobs.Open(ctx, sha)
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	if limit <= 0 {
		limit = maxInspectBytes
	}
	return io.ReadAll(io.LimitReader(rc, limit))
}

func (s *Server) resolveTargetVersion(ctx context.Context, proj *domain.Project, verStr string) (*domain.Version, error) {
	verStr = strings.TrimSpace(verStr)
	if verStr != "" {
		verNum, err := strconv.Atoi(verStr)
		if err != nil || verNum <= 0 {
			return nil, domain.NewError(domain.ErrInvalidRequest, "version must be a positive integer")
		}
		return s.store.GetVersionByNum(ctx, proj.ID, verNum)
	}
	if proj.ActiveVersionID != nil && *proj.ActiveVersionID != "" {
		return s.store.GetVersionByID(ctx, *proj.ActiveVersionID)
	}
	return nil, domain.NewError(domain.ErrVersionNotFound, "project has no active version")
}

func cleanSafeRelPath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.TrimPrefix(trimmed, "/")
	trimmed = strings.TrimPrefix(trimmed, "./")
	if trimmed == "" {
		return "", nil
	}
	return safepath.CleanRelPath(trimmed)
}

func isReadableTextExt(rel string) bool {
	switch strings.ToLower(path.Ext(rel)) {
	case ".html", ".htm", ".css", ".js", ".mjs", ".cjs", ".ts", ".json", ".md", ".markdown", ".svg", ".txt", ".xml":
		return true
	default:
		return false
	}
}

func isStaticAssetExt(rel string) bool {
	switch strings.ToLower(path.Ext(rel)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif", ".svg", ".ico",
		".woff", ".woff2", ".ttf", ".otf", ".eot",
		".mp4", ".webm", ".mp3", ".wav", ".ogg", ".pdf":
		return true
	default:
		return false
	}
}

func (s *Server) handleGetPages(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	proj, err := s.resolveProject(ctx, r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	if _, err := s.authorizeCommentAccess(r, proj, domain.ScopeRead, false); err != nil {
		writeError(w, r, err)
		return
	}
	ver, err := s.resolveTargetVersion(ctx, proj, r.URL.Query().Get("version"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	files, err := s.store.ListVersionFiles(ctx, ver.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	pageSpecs, err := s.store.ListPageSpecs(ctx, proj.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	sm, err := s.buildSiteMapForVersion(ctx, ver, files, pageSpecs)
	if err != nil {
		writeError(w, r, err)
		return
	}

	status := proj.DemandStatus
	if status == "" {
		status = domain.DemandDraft
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"project_slug":  proj.Slug,
		"project_name":  proj.Name,
		"version_num":   ver.VersionNum,
		"demand_status": status,
		"spec_markdown": proj.SpecMarkdown,
		"entry_path":    sm.EntryPath,
		"pages":         sm.Pages,
		"docs":          sm.Docs,
		"assets":        sm.Assets,
		"design_tokens": sm.DesignTokens,
	})
}

type upsertPageSpecRequest struct {
	PagePath     string `json:"page_path"`
	Title        string `json:"title"`
	SpecMarkdown string `json:"spec_markdown"`
}

func (s *Server) handleUpsertPageSpec(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	proj, err := s.resolveProject(ctx, r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}

	var req upsertPageSpecRequest
	if err := decodeJSON(r, &req, 2*1024*1024); err != nil {
		writeError(w, r, err)
		return
	}

	cleanPath, err := cleanSafeRelPath(req.PagePath)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if cleanPath == "" {
		cleanPath = "/"
	}
	if utf8.RuneCountInString(cleanPath) > 256 {
		writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "page_path is too long"))
		return
	}

	ps := &domain.PageSpec{
		ID:           idgen.NewID("psp"),
		ProjectID:    proj.ID,
		PagePath:     cleanPath,
		Title:        strings.TrimSpace(req.Title),
		SpecMarkdown: req.SpecMarkdown,
		UpdatedAt:    s.nowFunc().UTC(),
	}
	if err := s.store.UpsertPageSpec(ctx, ps); err != nil {
		writeError(w, r, err)
		return
	}

	p := principalFromContext(ctx)
	s.appendAudit(ctx, s.store, p.Actor, "page_spec.upsert", "project", proj.ID, map[string]any{
		"page_path": ps.PagePath,
	})

	writeJSON(w, http.StatusOK, ps)
}

func (s *Server) handleInspectPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	proj, err := s.resolveProject(ctx, r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	if _, err := s.authorizeCommentAccess(r, proj, domain.ScopeRead, false); err != nil {
		writeError(w, r, err)
		return
	}
	ver, err := s.resolveTargetVersion(ctx, proj, r.URL.Query().Get("version"))
	if err != nil {
		writeError(w, r, err)
		return
	}

	includeSource := true
	if incPtr, err := parseBoolQuery(r, "include_source"); err != nil {
		writeError(w, r, err)
		return
	} else if incPtr != nil {
		includeSource = *incPtr
	}

	insp, err := s.inspectVersionPage(ctx, ver, r.URL.Query().Get("path"), includeSource)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, insp)
}

func (s *Server) handleReadTextFile(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	proj, err := s.resolveProject(ctx, r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	if _, err := s.authorizeCommentAccess(r, proj, domain.ScopeRead, false); err != nil {
		writeError(w, r, err)
		return
	}
	ver, err := s.resolveTargetVersion(ctx, proj, r.URL.Query().Get("version"))
	if err != nil {
		writeError(w, r, err)
		return
	}

	rawPath := strings.TrimSpace(r.URL.Query().Get("path"))
	if rawPath == "" {
		rawPath = ver.EntryPath
	}
	cleanPath, err := safepath.CleanRelPath(strings.TrimPrefix(rawPath, "/"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	if !isReadableTextExt(cleanPath) {
		writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "only UTF-8 text files can be read via this endpoint"))
		return
	}

	vf, err := s.store.GetVersionFile(ctx, ver.ID, cleanPath)
	if err != nil {
		if domain.IsCode(err, domain.ErrBlobNotFound) || isErrNotFound(err) {
			writeError(w, r, domain.NewError(domain.ErrBlobNotFound, "file not found in version"))
			return
		}
		writeError(w, r, err)
		return
	}

	data, err := s.readBlobBounded(ctx, vf.SHA256, maxTextFileBytes)
	if err != nil {
		writeError(w, r, err)
		return
	}
	truncated := vf.SizeBytes > int64(maxTextFileBytes)
	if truncated {
		for len(data) > 0 && !utf8.Valid(data) {
			data = data[:len(data)-1]
		}
	} else if !utf8.Valid(data) {
		writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "file content is not valid UTF-8 text"))
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"rel_path":     vf.RelPath,
		"content_type": vf.ContentType,
		"size_bytes":   vf.SizeBytes,
		"content":      string(data),
		"truncated":    truncated,
	})
}

func (s *Server) handleSpecBrief(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	proj, err := s.resolveProject(ctx, r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	if _, err := s.authorizeCommentAccess(r, proj, domain.ScopeRead, false); err != nil {
		writeError(w, r, err)
		return
	}
	ver, err := s.resolveTargetVersion(ctx, proj, r.URL.Query().Get("version"))
	if err != nil {
		writeError(w, r, err)
		return
	}

	brief, err := s.compileProjectSpecBrief(ctx, proj, ver)
	if err != nil {
		writeError(w, r, err)
		return
	}

	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "markdown" || format == "md" {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-specs.md"`, proj.Slug))
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, brief.Markdown)
		return
	}

	writeJSON(w, http.StatusOK, brief)
}

type versionDiffResponse struct {
	*analyzer.VersionDiff
	FromVersion int `json:"from_version"`
	ToVersion   int `json:"to_version"`
}

func (s *Server) handleDiffVersions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	proj, err := s.resolveProject(ctx, r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	if _, err := s.authorizeCommentAccess(r, proj, domain.ScopeRead, false); err != nil {
		writeError(w, r, err)
		return
	}

	q := r.URL.Query()
	toVer, err := s.resolveTargetVersion(ctx, proj, q.Get("to"))
	if err != nil {
		writeError(w, r, err)
		return
	}

	fromStr := strings.TrimSpace(q.Get("from"))
	if fromStr == "" && toVer.VersionNum <= 1 {
		empty := &analyzer.VersionDiff{
			FromVersionNum: 0,
			ToVersionNum:   toVer.VersionNum,
			Files:          []analyzer.FileDiffEntry{},
		}
		writeJSON(w, http.StatusOK, versionDiffResponse{
			VersionDiff: empty,
			FromVersion: 0,
			ToVersion:   toVer.VersionNum,
		})
		return
	}

	var fromNum int
	if fromStr != "" {
		fromNum, err = strconv.Atoi(fromStr)
		if err != nil || fromNum <= 0 {
			writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "from must be a positive integer"))
			return
		}
	} else {
		fromNum = toVer.VersionNum - 1
	}

	diff, err := s.computeVersionDiff(ctx, proj, fromNum, toVer)
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, versionDiffResponse{
		VersionDiff: diff,
		FromVersion: diff.FromVersionNum,
		ToVersion:   diff.ToVersionNum,
	})
}

func (s *Server) handleAssetsZip(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	proj, err := s.resolveProject(ctx, r.PathValue("ref"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	if _, err := s.authorizeCommentAccess(r, proj, domain.ScopeRead, false); err != nil {
		writeError(w, r, err)
		return
	}
	ver, err := s.resolveTargetVersion(ctx, proj, r.URL.Query().Get("version"))
	if err != nil {
		writeError(w, r, err)
		return
	}

	files, err := s.store.ListVersionFiles(ctx, ver.ID)
	if err != nil {
		writeError(w, r, err)
		return
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	var writtenBytes int64
	for _, vf := range files {
		if !isStaticAssetExt(vf.RelPath) {
			continue
		}
		if writtenBytes+vf.SizeBytes > maxAssetsZipBytes {
			break
		}
		rc, _, openErr := s.blobs.Open(ctx, vf.SHA256)
		if openErr != nil {
			continue
		}
		fw, createErr := zw.Create(vf.RelPath)
		if createErr != nil {
			_ = rc.Close()
			_ = zw.Close()
			writeError(w, r, domain.WrapError(domain.ErrInternal, "failed to create zip entry", createErr))
			return
		}
		n, copyErr := io.Copy(fw, io.LimitReader(rc, maxAssetsZipBytes-writtenBytes))
		_ = rc.Close()
		if copyErr != nil {
			_ = zw.Close()
			writeError(w, r, domain.WrapError(domain.ErrInternal, "failed to write zip entry", copyErr))
			return
		}
		writtenBytes += n
	}
	if err := zw.Close(); err != nil {
		writeError(w, r, domain.WrapError(domain.ErrInternal, "failed to finalize zip archive", err))
		return
	}

	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-v%d-assets.zip"`, proj.Slug, ver.VersionNum))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

func (s *Server) buildSiteMapForVersion(ctx context.Context, ver *domain.Version, files []domain.VersionFile, pageSpecs []domain.PageSpec) (*analyzer.SiteMap, error) {
	return analyzer.BuildSiteMap(ctx, files, func(ctx context.Context, sha string) ([]byte, error) {
		return s.readBlobBounded(ctx, sha, maxInspectBytes)
	}, ver.EntryPath, pageSpecs)
}

func (s *Server) inspectVersionPage(ctx context.Context, ver *domain.Version, rawPath string, includeSource bool) (*analyzer.PageInspection, error) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" || trimmed == "/" {
		trimmed = ver.EntryPath
	}
	cleanPath, err := safepath.CleanRelPath(strings.TrimPrefix(trimmed, "/"))
	if err != nil {
		return nil, err
	}
	vf, err := s.store.GetVersionFile(ctx, ver.ID, cleanPath)
	if err != nil {
		return nil, domain.NewError(domain.ErrBlobNotFound, "page not found in version")
	}
	ext := strings.ToLower(path.Ext(cleanPath))
	if ext != ".html" && ext != ".htm" {
		return nil, domain.NewError(domain.ErrInvalidRequest, "page-inspect only supports HTML files")
	}
	if vf.SizeBytes > maxInspectBytes {
		return nil, domain.NewError(domain.ErrPayloadTooLarge, "page exceeds inspection size limit (2 MiB)")
	}
	content, err := s.readBlobBounded(ctx, vf.SHA256, maxInspectBytes)
	if err != nil {
		return nil, err
	}

	var cssChunks [][]byte
	cssBudget := maxCSSReadBytes
	if files, err := s.store.ListVersionFiles(ctx, ver.ID); err == nil {
		for _, f := range files {
			if cssBudget <= 0 {
				break
			}
			if strings.ToLower(path.Ext(f.RelPath)) != ".css" {
				continue
			}
			data, readErr := s.readBlobBounded(ctx, f.SHA256, int64(cssBudget))
			if readErr == nil && len(data) > 0 {
				cssChunks = append(cssChunks, data)
				cssBudget -= len(data)
			}
		}
	}

	insp, err := analyzer.InspectPage(ctx, cleanPath, content, cssChunks)
	if err != nil {
		return nil, err
	}
	if !includeSource {
		insp.SourceSnippet = ""
	}
	return insp, nil
}

func (s *Server) compileProjectSpecBrief(ctx context.Context, proj *domain.Project, ver *domain.Version) (*analyzer.SpecBrief, error) {
	files, err := s.store.ListVersionFiles(ctx, ver.ID)
	if err != nil {
		return nil, err
	}
	pageSpecs, err := s.store.ListPageSpecs(ctx, proj.ID)
	if err != nil {
		return nil, err
	}
	comments, _, err := s.store.ListComments(ctx, proj.ID, store.ListCommentsFilter{
		VersionID:        ver.ID,
		IncludeInherited: true,
		Limit:            500,
	})
	if err != nil {
		return nil, err
	}
	sm, err := s.buildSiteMapForVersion(ctx, ver, files, pageSpecs)
	if err != nil {
		return nil, err
	}

	shippedDocs := make(map[string]string)
	docCount := 0
	for _, f := range files {
		if docCount >= maxShippedDocs {
			break
		}
		ext := strings.ToLower(path.Ext(f.RelPath))
		if ext != ".md" && ext != ".markdown" {
			continue
		}
		if data, readErr := s.readBlobBounded(ctx, f.SHA256, maxShippedDocSize); readErr == nil {
			if utf8.Valid(data) {
				shippedDocs[f.RelPath] = string(data)
				docCount++
			}
		}
	}

	return analyzer.CompileSpecBrief(*proj, ver, sm, shippedDocs, pageSpecs, comments), nil
}

func (s *Server) computeVersionDiff(ctx context.Context, proj *domain.Project, fromNum int, toVer *domain.Version) (*analyzer.VersionDiff, error) {
	fromVer, err := s.store.GetVersionByNum(ctx, proj.ID, fromNum)
	if err != nil {
		return nil, err
	}
	fromFiles, err := s.store.ListVersionFiles(ctx, fromVer.ID)
	if err != nil {
		return nil, err
	}
	toFiles, err := s.store.ListVersionFiles(ctx, toVer.ID)
	if err != nil {
		return nil, err
	}
	fromComments, _, _ := s.store.ListComments(ctx, proj.ID, store.ListCommentsFilter{
		VersionID: fromVer.ID,
		Limit:     500,
	})
	toComments, _, _ := s.store.ListComments(ctx, proj.ID, store.ListCommentsFilter{
		VersionID: toVer.ID,
		Limit:     500,
	})

	return analyzer.DiffVersions(ctx, *fromVer, *toVer, fromFiles, toFiles, func(ctx context.Context, sha string) ([]byte, error) {
		return s.readBlobBounded(ctx, sha, maxTextFileBytes)
	}, fromComments, toComments)
}
