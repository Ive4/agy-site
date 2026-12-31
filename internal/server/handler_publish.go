package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/auth"
	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/idgen"
	"github.com/devsite/devsite/internal/pkg/mimeutil"
	"github.com/devsite/devsite/internal/pkg/safepath"
	"github.com/devsite/devsite/internal/pkg/safezip"
	"github.com/devsite/devsite/internal/store"
	"github.com/devsite/devsite/internal/viewer"
	"github.com/devsite/devsite/internal/webhook"
)

type publishPlanFileReq struct {
	RelPath     string `json:"rel_path"`
	SHA256      string `json:"sha256"`
	SizeBytes   int64  `json:"size_bytes"`
	ContentType string `json:"content_type"`
}

type publishPlanRequest struct {
	ProjectSlug string               `json:"project_slug"`
	ProjectName string               `json:"project_name"`
	AutoCreate  *bool                `json:"auto_create"`
	SourceType  domain.SourceType    `json:"source_type"`
	EntryPath   string               `json:"entry_path"`
	Files       []publishPlanFileReq `json:"files"`
}

func (s *Server) handlePublishPlan(w http.ResponseWriter, r *http.Request) {
	var req publishPlanRequest
	if err := decodeJSON(r, &req, 16*1024*1024); err != nil {
		writeError(w, r, err)
		return
	}

	slug := strings.TrimSpace(req.ProjectSlug)
	if err := domain.ValidateSlug(slug); err != nil {
		writeError(w, r, err)
		return
	}

	autoCreate := true
	if req.AutoCreate != nil {
		autoCreate = *req.AutoCreate
	}
	if !autoCreate {
		if _, err := s.store.GetProjectBySlug(r.Context(), slug); err != nil {
			writeError(w, r, err)
			return
		}
	}

	sourceType := req.SourceType
	if sourceType == "" {
		sourceType = domain.SourceStaticDir
	}
	if err := domain.ValidateSourceType(sourceType); err != nil {
		writeError(w, r, err)
		return
	}

	if len(req.Files) == 0 {
		writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "files list cannot be empty"))
		return
	}
	if len(req.Files) > s.cfg.MaxFiles {
		writeError(w, r, domain.NewError(domain.ErrFileCountExceeded, fmt.Sprintf("file count %d exceeds limit %d", len(req.Files), s.cfg.MaxFiles)))
		return
	}

	entryPath := strings.TrimSpace(req.EntryPath)
	if entryPath == "" {
		entryPath = "index.html"
	}
	cleanEntry, err := safepath.CleanRelPath(entryPath)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if safepath.IsHardForbidden(cleanEntry) {
		writeError(w, r, domain.NewError(domain.ErrForbiddenFile, fmt.Sprintf("entry path %q is forbidden by security policy", cleanEntry)))
		return
	}

	sessionFiles := make([]domain.UploadSessionFile, 0, len(req.Files))
	manifestEntries := make([]domain.ManifestEntry, 0, len(req.Files))
	seenPaths := make(map[string]struct{}, len(req.Files))
	uniqueHashes := make([]string, 0, len(req.Files))
	seenHashes := make(map[string]struct{}, len(req.Files))
	var totalBytes int64
	entryFound := false

	for _, f := range req.Files {
		cleanRel, err := safepath.CleanRelPath(f.RelPath)
		if err != nil {
			writeError(w, r, err)
			return
		}
		if safepath.IsHardForbidden(cleanRel) {
			writeError(w, r, domain.NewError(domain.ErrForbiddenFile, fmt.Sprintf("forbidden sensitive file blocked: %q", cleanRel)).
				WithDetail("path", cleanRel))
			return
		}
		if _, dup := seenPaths[cleanRel]; dup {
			writeError(w, r, domain.NewError(domain.ErrInvalidRequest, fmt.Sprintf("duplicate rel_path: %q", cleanRel)))
			return
		}
		seenPaths[cleanRel] = struct{}{}

		sha := strings.ToLower(strings.TrimSpace(f.SHA256))
		if err := domain.ValidateSHA256(sha); err != nil {
			writeError(w, r, err)
			return
		}
		if f.SizeBytes < 0 {
			writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "file size_bytes must be non-negative"))
			return
		}
		if f.SizeBytes > s.cfg.MaxFileBytes {
			writeError(w, r, domain.NewError(domain.ErrPayloadTooLarge, fmt.Sprintf("file %q exceeds max single-file size (%d bytes)", cleanRel, s.cfg.MaxFileBytes)))
			return
		}
		totalBytes += f.SizeBytes
		if totalBytes > s.cfg.MaxVersionBytes {
			writeError(w, r, domain.NewError(domain.ErrPayloadTooLarge, fmt.Sprintf("total version size exceeds limit (%d bytes)", s.cfg.MaxVersionBytes)))
			return
		}

		if cleanRel == cleanEntry {
			entryFound = true
		}

		ct := mimeutil.DetectContentType(cleanRel)
		sessionFiles = append(sessionFiles, domain.UploadSessionFile{
			RelPath:     cleanRel,
			SHA256:      sha,
			SizeBytes:   f.SizeBytes,
			ContentType: ct,
		})
		manifestEntries = append(manifestEntries, domain.ManifestEntry{
			RelPath:   cleanRel,
			SHA256:    sha,
			SizeBytes: f.SizeBytes,
		})
		if _, ok := seenHashes[sha]; !ok {
			seenHashes[sha] = struct{}{}
			uniqueHashes = append(uniqueHashes, sha)
		}
	}

	if !entryFound {
		writeError(w, r, domain.NewError(domain.ErrPreflightBlocked, fmt.Sprintf("entry_path %q not found in files manifest", cleanEntry)))
		return
	}

	manifestSHA, err := domain.ComputeManifestSHA256(manifestEntries)
	if err != nil {
		writeError(w, r, err)
		return
	}

	ctx := r.Context()
	existingMap, err := s.store.FindExistingBlobs(ctx, uniqueHashes)
	if err != nil {
		writeError(w, r, err)
		return
	}

	missingBlobs := make([]string, 0)
	reusedHashes := make([]string, 0)
	for _, h := range uniqueHashes {
		if _, inDB := existingMap[h]; inDB {
			if ok, _ := s.blobs.Exists(ctx, h); ok {
				reusedHashes = append(reusedHashes, h)
				continue
			}
		}
		missingBlobs = append(missingBlobs, h)
	}

	now := s.nowFunc().UTC()
	if len(reusedHashes) > 0 {
		_ = s.store.TouchBlobs(ctx, reusedHashes, now)
	}

	projectName := strings.TrimSpace(req.ProjectName)
	if projectName == "" {
		projectName = slug
	}

	sess := &domain.UploadSession{
		ID:             idgen.NewID("ups"),
		ProjectSlug:    slug,
		ProjectName:    projectName,
		AutoCreate:     autoCreate,
		SourceType:     sourceType,
		EntryPath:      cleanEntry,
		ManifestSHA256: manifestSHA,
		Files:          sessionFiles,
		TotalBytes:     totalBytes,
		ExpiresAt:      now.Add(s.cfg.UploadSessionTTL),
		CreatedAt:      now,
	}
	if err := s.store.CreateUploadSession(ctx, sess); err != nil {
		writeError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"upload_session_id": sess.ID,
		"expires_at":        sess.ExpiresAt,
		"manifest_sha256":   manifestSHA,
		"missing_blobs":     missingBlobs,
		"reused_blobs":      len(reusedHashes),
		"total_files":       len(sessionFiles),
		"total_bytes":       totalBytes,
		"limits": map[string]any{
			"max_file_bytes":    s.cfg.MaxFileBytes,
			"max_version_bytes": s.cfg.MaxVersionBytes,
			"max_files":         s.cfg.MaxFiles,
		},
	})
}

func (s *Server) handleUploadBlob(w http.ResponseWriter, r *http.Request) {
	sha := strings.ToLower(strings.TrimSpace(r.PathValue("sha256")))
	if err := domain.ValidateSHA256(sha); err != nil {
		writeError(w, r, err)
		return
	}

	ctx := r.Context()
	meta, err := s.blobs.Put(ctx, r.Body, sha, s.cfg.MaxFileBytes)
	if err != nil {
		writeError(w, r, err)
		return
	}

	ct := strings.TrimSpace(r.Header.Get("X-Blob-Content-Type"))
	if ct == "" {
		ct = "application/octet-stream"
	}

	if err := s.store.UpsertBlob(ctx, &domain.Blob{
		SHA256:      meta.SHA256,
		SizeBytes:   meta.SizeBytes,
		ContentType: ct,
		StorageKey:  meta.StorageKey,
		RefCount:    0,
		CreatedAt:   s.nowFunc().UTC(),
	}); err != nil {
		writeError(w, r, err)
		return
	}

	status := http.StatusCreated
	if meta.Existed {
		status = http.StatusOK
	}
	writeJSON(w, status, map[string]any{
		"sha256":     meta.SHA256,
		"size_bytes": meta.SizeBytes,
		"existed":    meta.Existed,
	})
}

type publishCommitRequest struct {
	UploadSessionID string             `json:"upload_session_id"`
	ManifestSHA256  string             `json:"manifest_sha256"`
	Label           string             `json:"label"`
	Changelog       string             `json:"changelog"`
	Activate        *bool              `json:"activate"`
	AccessMode      *domain.AccessMode `json:"access_mode"`
	Password        *string            `json:"password"`
	TTL             *string            `json:"ttl"`
}

func (s *Server) handlePublishCommit(w http.ResponseWriter, r *http.Request) {
	var req publishCommitRequest
	if err := decodeJSON(r, &req, 64*1024); err != nil {
		writeError(w, r, err)
		return
	}

	sessID := strings.TrimSpace(req.UploadSessionID)
	if sessID == "" {
		writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "upload_session_id is required"))
		return
	}

	ctx := r.Context()
	now := s.nowFunc().UTC()

	sess, err := s.store.GetUploadSession(ctx, sessID)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if sess.IsExpired(now) {
		_ = s.store.DeleteUploadSession(ctx, sess.ID)
		writeError(w, r, domain.NewError(domain.ErrPublishSessionExpired, "publish upload session has expired"))
		return
	}

	manifestEntries := make([]domain.ManifestEntry, len(sess.Files))
	uniqueHashes := make([]string, 0, len(sess.Files))
	seenHashes := make(map[string]struct{}, len(sess.Files))
	for i, f := range sess.Files {
		manifestEntries[i] = domain.ManifestEntry{
			RelPath:   f.RelPath,
			SHA256:    f.SHA256,
			SizeBytes: f.SizeBytes,
		}
		if _, ok := seenHashes[f.SHA256]; !ok {
			seenHashes[f.SHA256] = struct{}{}
			uniqueHashes = append(uniqueHashes, f.SHA256)
		}
	}

	computedManifest, err := domain.ComputeManifestSHA256(manifestEntries)
	if err != nil {
		writeError(w, r, err)
		return
	}
	if reqManifest := strings.ToLower(strings.TrimSpace(req.ManifestSHA256)); reqManifest != "" && reqManifest != computedManifest {
		writeError(w, r, domain.NewError(domain.ErrInvalidRequest, "manifest_sha256 does not match planned file manifest").
			WithDetails(map[string]any{
				"expected": computedManifest,
				"provided": reqManifest,
			}))
		return
	}

	existingMap, err := s.store.FindExistingBlobs(ctx, uniqueHashes)
	if err != nil {
		writeError(w, r, err)
		return
	}
	missing := make([]string, 0)
	for _, h := range uniqueHashes {
		if _, inDB := existingMap[h]; !inDB {
			missing = append(missing, h)
			continue
		}
		if ok, _ := s.blobs.Exists(ctx, h); !ok {
			missing = append(missing, h)
		}
	}
	if len(missing) > 0 {
		writeError(w, r, domain.NewError(domain.ErrMissingBlobsIncomplete, "some planned blobs have not been uploaded yet").
			WithDetail("missing_blobs", missing))
		return
	}

	activate := true
	if req.Activate != nil {
		activate = *req.Activate
	}

	p := principalFromContext(ctx)
	status, resp, err := s.commitVersion(ctx, commitParams{
		Actor:           p.Actor,
		ProjectSlug:     sess.ProjectSlug,
		ProjectName:     sess.ProjectName,
		AutoCreate:      sess.AutoCreate,
		SourceType:      sess.SourceType,
		EntryPath:       sess.EntryPath,
		ManifestSHA256:  computedManifest,
		Files:           sess.Files,
		TotalBytes:      sess.TotalBytes,
		Label:           strings.TrimSpace(req.Label),
		Changelog:       strings.TrimSpace(req.Changelog),
		Activate:        activate,
		AccessMode:      req.AccessMode,
		Password:        req.Password,
		TTL:             req.TTL,
		UploadSessionID: sess.ID,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, status, resp)
}

type archiveMetaRequest struct {
	ProjectSlug string             `json:"project_slug"`
	ProjectName string             `json:"project_name"`
	EntryPath   string             `json:"entry_path"`
	Label       string             `json:"label"`
	Changelog   string             `json:"changelog"`
	Activate    *bool              `json:"activate"`
	AccessMode  *domain.AccessMode `json:"access_mode"`
	Password    *string            `json:"password"`
	TTL         *string            `json:"ttl"`
}

func (s *Server) handlePublishArchive(w http.ResponseWriter, r *http.Request) {
	// Cap total HTTP request body to MaxArchiveBytes + 4 MiB multipart metadata overhead.
	maxBody := s.cfg.MaxArchiveBytes + 4*1024*1024
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)

	if err := r.ParseMultipartForm(8 * 1024 * 1024); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, r, domain.NewError(domain.ErrPayloadTooLarge, "archive upload exceeds maximum allowed size"))
			return
		}
		writeError(w, r, domain.WrapError(domain.ErrInvalidRequest, "invalid multipart/form-data request", err))
		return
	}
	if r.MultipartForm != nil {
		defer func() { _ = r.MultipartForm.RemoveAll() }()
	}

	var meta archiveMetaRequest
	if rawMeta := strings.TrimSpace(r.FormValue("meta")); rawMeta != "" {
		if err := json.Unmarshal([]byte(rawMeta), &meta); err != nil {
			writeError(w, r, domain.WrapError(domain.ErrInvalidRequest, "invalid meta JSON field", err))
			return
		}
	}
	// Allow flat form field fallbacks.
	if meta.ProjectSlug == "" {
		meta.ProjectSlug = strings.TrimSpace(r.FormValue("project_slug"))
	}
	if meta.ProjectName == "" {
		meta.ProjectName = strings.TrimSpace(r.FormValue("project_name"))
	}
	if meta.EntryPath == "" {
		meta.EntryPath = strings.TrimSpace(r.FormValue("entry_path"))
	}
	if meta.Label == "" {
		meta.Label = strings.TrimSpace(r.FormValue("label"))
	}
	if meta.Changelog == "" {
		meta.Changelog = strings.TrimSpace(r.FormValue("changelog"))
	}
	if meta.AccessMode == nil {
		if am := strings.TrimSpace(r.FormValue("access_mode")); am != "" {
			m := domain.AccessMode(am)
			meta.AccessMode = &m
		}
	}
	if meta.Password == nil {
		if pw := r.FormValue("password"); pw != "" {
			meta.Password = &pw
		}
	}
	if meta.TTL == nil {
		if ttl := strings.TrimSpace(r.FormValue("ttl")); ttl != "" {
			meta.TTL = &ttl
		}
	}

	slug := strings.TrimSpace(meta.ProjectSlug)
	if err := domain.ValidateSlug(slug); err != nil {
		writeError(w, r, err)
		return
	}

	filePart, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, r, domain.WrapError(domain.ErrInvalidRequest, "missing multipart 'file' field", err))
		return
	}
	defer filePart.Close()

	// Copy zip upload to a temporary file so archive/zip gets an io.ReaderAt without holding 100 MiB in RAM.
	tmpFile, err := os.CreateTemp("", "devsite-archive-*.zip")
	if err != nil {
		writeError(w, r, domain.WrapError(domain.ErrInternal, "failed to create temp archive file", err))
		return
	}
	tmpPath := tmpFile.Name()
	defer func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
	}()

	archiveSize, err := io.Copy(tmpFile, io.LimitReader(filePart, s.cfg.MaxArchiveBytes+1))
	if err != nil {
		writeError(w, r, domain.WrapError(domain.ErrInvalidRequest, "failed to read archive upload", err))
		return
	}
	if archiveSize > s.cfg.MaxArchiveBytes {
		writeError(w, r, domain.NewError(domain.ErrPayloadTooLarge, fmt.Sprintf("archive exceeds maximum size of %d bytes", s.cfg.MaxArchiveBytes)))
		return
	}

	ctx := r.Context()
	now := s.nowFunc().UTC()

	opts := safezip.DefaultOptions()
	opts.MaxArchiveBytes = s.cfg.MaxArchiveBytes
	opts.MaxTotalUncompressedBytes = s.cfg.MaxVersionBytes
	opts.MaxFileBytes = s.cfg.MaxFileBytes
	opts.MaxFiles = s.cfg.MaxFiles
	opts.StripSingleRootDir = true
	opts.SkipForbidden = false

	extractedFiles := make([]domain.UploadSessionFile, 0)
	manifestEntries := make([]domain.ManifestEntry, 0)

	stats, err := safezip.Extract(tmpFile, archiveSize, opts, func(entry safezip.Entry, rc io.Reader) error {
		blobMeta, putErr := s.blobs.Put(ctx, rc, "", s.cfg.MaxFileBytes)
		if putErr != nil {
			return putErr
		}
		if err := s.store.UpsertBlob(ctx, &domain.Blob{
			SHA256:      blobMeta.SHA256,
			SizeBytes:   blobMeta.SizeBytes,
			ContentType: entry.ContentType,
			StorageKey:  blobMeta.StorageKey,
			RefCount:    0,
			CreatedAt:   now,
		}); err != nil {
			return err
		}
		extractedFiles = append(extractedFiles, domain.UploadSessionFile{
			RelPath:     entry.RelPath,
			SHA256:      blobMeta.SHA256,
			SizeBytes:   blobMeta.SizeBytes,
			ContentType: entry.ContentType,
		})
		manifestEntries = append(manifestEntries, domain.ManifestEntry{
			RelPath:   entry.RelPath,
			SHA256:    blobMeta.SHA256,
			SizeBytes: blobMeta.SizeBytes,
		})
		return nil
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	if len(extractedFiles) == 0 {
		writeError(w, r, domain.NewError(domain.ErrArchiveUnsafe, "archive contains no regular files"))
		return
	}

	entryPath, err := detectArchiveEntryPath(meta.EntryPath, extractedFiles)
	if err != nil {
		writeError(w, r, err)
		return
	}

	manifestSHA, err := domain.ComputeManifestSHA256(manifestEntries)
	if err != nil {
		writeError(w, r, err)
		return
	}

	projectName := strings.TrimSpace(meta.ProjectName)
	if projectName == "" {
		projectName = slug
	}
	activate := true
	if meta.Activate != nil {
		activate = *meta.Activate
	}

	p := principalFromContext(ctx)
	status, resp, err := s.commitVersion(ctx, commitParams{
		Actor:          p.Actor,
		ProjectSlug:    slug,
		ProjectName:    projectName,
		AutoCreate:     true,
		SourceType:     domain.SourceZipArchive,
		EntryPath:      entryPath,
		ManifestSHA256: manifestSHA,
		Files:          extractedFiles,
		TotalBytes:     stats.TotalBytes,
		Label:          strings.TrimSpace(meta.Label),
		Changelog:      strings.TrimSpace(meta.Changelog),
		Activate:       activate,
		AccessMode:     meta.AccessMode,
		Password:       meta.Password,
		TTL:            meta.TTL,
	})
	if err != nil {
		writeError(w, r, err)
		return
	}
	writeJSON(w, status, resp)
}

func detectArchiveEntryPath(requested string, files []domain.UploadSessionFile) (string, error) {
	pathSet := make(map[string]struct{}, len(files))
	var rootHTML []string
	var anyHTML []string
	for _, f := range files {
		pathSet[f.RelPath] = struct{}{}
		ext := strings.ToLower(path.Ext(f.RelPath))
		if ext == ".html" || ext == ".htm" {
			anyHTML = append(anyHTML, f.RelPath)
			if !strings.ContainsRune(f.RelPath, '/') {
				rootHTML = append(rootHTML, f.RelPath)
			}
		}
	}

	if req := strings.TrimSpace(requested); req != "" {
		cleanReq, err := safepath.CleanRelPath(req)
		if err != nil {
			return "", err
		}
		if _, ok := pathSet[cleanReq]; !ok {
			return "", domain.NewError(domain.ErrArchiveUnsafe, fmt.Sprintf("specified entry_path %q not found in archive", cleanReq))
		}
		return cleanReq, nil
	}

	if _, ok := pathSet["index.html"]; ok {
		return "index.html", nil
	}
	if _, ok := pathSet["start.html"]; ok {
		return "start.html", nil
	}
	if len(rootHTML) > 0 {
		slices.Sort(rootHTML)
		return rootHTML[0], nil
	}
	if len(anyHTML) > 0 {
		slices.Sort(anyHTML)
		return anyHTML[0], nil
	}
	return "", domain.NewError(domain.ErrArchiveUnsafe, "archive contains no valid HTML entry file")
}

type commitParams struct {
	Actor           string
	ProjectSlug     string
	ProjectName     string
	AutoCreate      bool
	SourceType      domain.SourceType
	EntryPath       string
	ManifestSHA256  string
	Files           []domain.UploadSessionFile
	TotalBytes      int64
	Label           string
	Changelog       string
	Activate        bool
	AccessMode      *domain.AccessMode
	Password        *string
	TTL             *string
	UploadSessionID string
}

func (s *Server) commitVersion(ctx context.Context, cp commitParams) (int, map[string]any, error) {
	now := s.nowFunc().UTC()

	// Pre-validate optional access mode / password / TTL before opening SQLite write transaction.
	var (
		hasAccessMode bool
		newAccessMode domain.AccessMode
		newPwHash     string
		hasNewPw      bool
		hasTTL        bool
		newExpiresAt  *time.Time
	)
	if cp.AccessMode != nil && *cp.AccessMode != "" {
		if err := domain.ValidateAccessMode(*cp.AccessMode); err != nil {
			return 0, nil, err
		}
		hasAccessMode = true
		newAccessMode = *cp.AccessMode
	}
	if cp.Password != nil && *cp.Password != "" {
		h, err := auth.HashPassword(*cp.Password)
		if err != nil {
			return 0, nil, err
		}
		newPwHash = h
		hasNewPw = true
	}
	if cp.TTL != nil {
		exp, err := domain.ParseTTL(*cp.TTL, now)
		if err != nil {
			return 0, nil, err
		}
		hasTTL = true
		newExpiresAt = exp
	}

	var (
		proj         *domain.Project
		ver          *domain.Version
		deduplicated bool
	)

	err := s.store.Tx(ctx, func(tx store.Store) error {
		existingProj, getErr := tx.GetProjectBySlug(ctx, cp.ProjectSlug)
		if getErr != nil {
			if !domain.IsCode(getErr, domain.ErrProjectNotFound) {
				return getErr
			}
			if !cp.AutoCreate {
				return getErr
			}
			mode := domain.AccessPublic
			if hasAccessMode {
				mode = newAccessMode
			}
			if mode == domain.AccessPassword && !hasNewPw {
				return domain.NewError(domain.ErrInvalidRequest, "password is required when access_mode is password")
			}
			proj = &domain.Project{
				ID:           idgen.NewID("prj"),
				Slug:         cp.ProjectSlug,
				Name:         cp.ProjectName,
				AccessMode:   mode,
				PasswordHash: newPwHash,
				ExpiresAt:    newExpiresAt,
				CreatedAt:    now,
				UpdatedAt:    now,
			}
			if err := tx.CreateProject(ctx, proj); err != nil {
				return err
			}
		} else {
			proj = existingProj
			policyChanged := false
			if hasAccessMode && proj.AccessMode != newAccessMode {
				proj.AccessMode = newAccessMode
				if newAccessMode == domain.AccessPublic {
					proj.PasswordHash = ""
				}
				policyChanged = true
			}
			if hasNewPw {
				proj.PasswordHash = newPwHash
				policyChanged = true
			}
			if proj.AccessMode == domain.AccessPassword && proj.PasswordHash == "" {
				return domain.NewError(domain.ErrInvalidRequest, "password is required when access_mode is password")
			}
			if hasTTL {
				proj.ExpiresAt = newExpiresAt
				policyChanged = true
			}
			if policyChanged {
				if err := tx.UpdateProject(ctx, proj); err != nil {
					return err
				}
			}

			// Idempotent manifest deduplication: if an existing version on this project
			// (checking active version first, then latest version) already matches the canonical manifest & entry,
			// reuse it without creating a redundant version row.
			versions, listErr := tx.ListVersions(ctx, proj.ID)
			if listErr != nil {
				return listErr
			}
			for i := range versions {
				cand := versions[i]
				if cand.ManifestSHA256 == cp.ManifestSHA256 && cand.EntryPath == cp.EntryPath {
					ver = &cand
					deduplicated = true
					if cp.Activate && (proj.ActiveVersionID == nil || *proj.ActiveVersionID != ver.ID) {
						if err := tx.SetActiveVersion(ctx, proj.ID, ver.ID); err != nil {
							return err
						}
						vID := ver.ID
						proj.ActiveVersionID = &vID
					}
					break
				}
			}
		}

		if !deduplicated {
			verNum, err := tx.NextVersionNum(ctx, proj.ID)
			if err != nil {
				return err
			}
			ver = &domain.Version{
				ID:             idgen.NewID("ver"),
				ProjectID:      proj.ID,
				VersionNum:     verNum,
				Label:          cp.Label,
				EntryPath:      cp.EntryPath,
				FileCount:      len(cp.Files),
				TotalBytes:     cp.TotalBytes,
				ManifestSHA256: cp.ManifestSHA256,
				SourceType:     cp.SourceType,
				Changelog:      cp.Changelog,
				CreatedAt:      now,
			}

			verFiles := make([]domain.VersionFile, len(cp.Files))
			for i, f := range cp.Files {
				verFiles[i] = domain.VersionFile{
					VersionID:   ver.ID,
					RelPath:     f.RelPath,
					SHA256:      f.SHA256,
					SizeBytes:   f.SizeBytes,
					ContentType: f.ContentType,
				}
			}

			if err := tx.CreateVersionWithFiles(ctx, ver, verFiles); err != nil {
				return err
			}
			if cp.Activate {
				if err := tx.SetActiveVersion(ctx, proj.ID, ver.ID); err != nil {
					return err
				}
				vID := ver.ID
				proj.ActiveVersionID = &vID
			}

			s.appendAudit(ctx, tx, cp.Actor, "version.publish", "project", proj.ID, map[string]any{
				"slug":            proj.Slug,
				"version_id":      ver.ID,
				"version_num":     ver.VersionNum,
				"file_count":      ver.FileCount,
				"total_bytes":     ver.TotalBytes,
				"manifest_sha256": ver.ManifestSHA256,
				"source_type":     ver.SourceType,
			})
		}

		if cp.UploadSessionID != "" {
			_ = tx.DeleteUploadSession(ctx, cp.UploadSessionID)
		}
		return nil
	})
	if err != nil {
		return 0, nil, err
	}

	latestURL := viewer.LatestURL(s.cfg.PublicURL, proj.Slug)
	versionURL := viewer.VersionURL(s.cfg.PublicURL, proj.Slug, ver.VersionNum)
	sandboxURL := viewer.SandboxURL(s.cfg.PublicURL, s.cfg.PreviewDomain, proj.Slug, ver.VersionNum, ver.EntryPath)

	if !deduplicated && s.webhooks != nil {
		s.webhooks.Dispatch(ctx, webhook.EventVersionPublished, webhook.EventPayload{
			ProjectSlug:  proj.Slug,
			ProjectName:  proj.Name,
			DemandStatus: string(proj.DemandStatus),
			VersionNum:   ver.VersionNum,
			PreviewURL:   latestURL,
			Actor:        cp.Actor,
			Summary:      fmt.Sprintf("%s published v%d", proj.Name, ver.VersionNum),
			Detail:       ver.Changelog,
			Timestamp:    ver.CreatedAt,
		})
	}

	resp := map[string]any{
		"project_id":      proj.ID,
		"project_slug":    proj.Slug,
		"version_id":      ver.ID,
		"version_num":     ver.VersionNum,
		"label":           ver.Label,
		"entry_path":      ver.EntryPath,
		"file_count":      ver.FileCount,
		"total_bytes":     ver.TotalBytes,
		"manifest_sha256": ver.ManifestSHA256,
		"deduplicated":    deduplicated,
		"urls": map[string]string{
			"latest":  latestURL,
			"version": versionURL,
			"sandbox": sandboxURL,
		},
		"latest_url":  latestURL,
		"version_url": versionURL,
		"sandbox_url": sandboxURL,
		"access_mode": proj.AccessMode,
		"created_at":  ver.CreatedAt,
	}
	if proj.ExpiresAt != nil {
		resp["expires_at"] = proj.ExpiresAt
	}

	status := http.StatusCreated
	if deduplicated {
		status = http.StatusOK
	}
	return status, resp, nil
}
