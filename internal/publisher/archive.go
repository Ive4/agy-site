package publisher

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/safepath"
	"github.com/devsite/devsite/internal/pkg/safezip"
)

// BuildArchive writes a safe, deterministic ZIP archive of the scanned files to w.
// All paths are validated against traversal and the hard security blacklist before writing.
func BuildArchive(ctx context.Context, files []FileManifestEntry, w io.Writer) (int64, error) {
	cw := &countingWriter{w: w, limit: safezip.MaxArchiveBytes}
	zw := zip.NewWriter(cw)

	for _, entry := range files {
		if err := ctx.Err(); err != nil {
			_ = zw.Close()
			return cw.n, err
		}
		cleanRel, err := safepath.CleanRelPath(entry.RelPath)
		if err != nil {
			_ = zw.Close()
			return cw.n, err
		}
		if safepath.IsHardForbidden(cleanRel) {
			_ = zw.Close()
			return cw.n, domain.NewError(domain.ErrForbiddenFile, fmt.Sprintf("refusing to archive forbidden file %q", cleanRel))
		}

		hdr := &zip.FileHeader{
			Name:   cleanRel,
			Method: zip.Deflate,
		}
		hdr.SetMode(0o644)

		fw, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			return cw.n, domain.WrapError(domain.ErrInternal, fmt.Sprintf("failed to add zip entry %q", cleanRel), err)
		}

		f, err := os.Open(entry.AbsPath)
		if err != nil {
			_ = zw.Close()
			return cw.n, domain.WrapError(domain.ErrInvalidPath, fmt.Sprintf("failed to open %q for archiving", cleanRel), err)
		}
		_, copyErr := io.Copy(fw, f)
		_ = f.Close()
		if copyErr != nil {
			_ = zw.Close()
			return cw.n, copyErr
		}
	}

	if err := zw.Close(); err != nil {
		return cw.n, err
	}
	return cw.n, nil
}

// PublishArchive packages scanned files into a temporary ZIP archive and uploads it
// via the remote POST /api/v1/publish/archive fallback channel.
func PublishArchive(ctx context.Context, client *Client, files []FileManifestEntry, meta ArchivePublishMeta) (*CommitPublishResponse, error) {
	if client == nil {
		return nil, domain.NewError(domain.ErrInvalidRequest, "publisher client is nil")
	}

	tmp, err := os.CreateTemp("", "devsite-archive-*.zip")
	if err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "failed to create temporary archive file", err)
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}()

	if _, err := BuildArchive(ctx, files, tmp); err != nil {
		return nil, err
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		return nil, domain.WrapError(domain.ErrInternal, "failed to seek temporary archive file", err)
	}

	filename := "prototype.zip"
	if meta.ProjectSlug != "" {
		filename = meta.ProjectSlug + ".zip"
	}
	return client.UploadArchive(ctx, tmp, filename, meta)
}

type countingWriter struct {
	w     io.Writer
	n     int64
	limit int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	if c.limit > 0 && c.n+int64(len(p)) > c.limit {
		return 0, domain.NewError(domain.ErrPayloadTooLarge, fmt.Sprintf("archive exceeds maximum allowed size (%d bytes)", c.limit))
	}
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}
