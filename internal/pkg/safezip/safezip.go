package safezip

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/mimeutil"
	"github.com/devsite/devsite/internal/pkg/safepath"
)

// Hard security limits matching docs/02 §4.5.
const (
	MaxArchiveBytes           int64   = 100 * 1024 * 1024 // 100 MiB
	MaxTotalUncompressedBytes int64   = 200 * 1024 * 1024 // 200 MiB
	MaxFileBytes              int64   = 50 * 1024 * 1024  // 50 MiB
	MaxFiles                  int     = 5000
	MaxPathDepth              int     = domain.MaxPathDepth
	MaxCompressionRatio       float64 = 100.0
	RatioCheckMinBytes        int64   = 10 * 1024 * 1024 // 10 MiB
)

// ExtractOptions configures safe streaming ZIP extraction.
// Zero values fall back to the hard security defaults; values above hard defaults are capped.
type ExtractOptions struct {
	MaxArchiveBytes           int64
	MaxTotalUncompressedBytes int64
	MaxFileBytes              int64
	MaxFiles                  int
	MaxCompressionRatio       float64
	RatioCheckMinBytes        int64
	StripSingleRootDir        bool // Automatically strip a single common top-level directory
	SkipForbidden             bool // If false (default), hard-forbidden files fail with ERR_FORBIDDEN_FILE
}

// DefaultOptions returns standard production extraction options.
func DefaultOptions() ExtractOptions {
	return ExtractOptions{
		MaxArchiveBytes:           MaxArchiveBytes,
		MaxTotalUncompressedBytes: MaxTotalUncompressedBytes,
		MaxFileBytes:              MaxFileBytes,
		MaxFiles:                  MaxFiles,
		MaxCompressionRatio:       MaxCompressionRatio,
		RatioCheckMinBytes:        RatioCheckMinBytes,
		StripSingleRootDir:        true,
		SkipForbidden:             false,
	}
}

func (o ExtractOptions) normalize() ExtractOptions {
	if o.MaxArchiveBytes <= 0 || o.MaxArchiveBytes > MaxArchiveBytes {
		o.MaxArchiveBytes = MaxArchiveBytes
	}
	if o.MaxTotalUncompressedBytes <= 0 || o.MaxTotalUncompressedBytes > MaxTotalUncompressedBytes {
		o.MaxTotalUncompressedBytes = MaxTotalUncompressedBytes
	}
	if o.MaxFileBytes <= 0 || o.MaxFileBytes > MaxFileBytes {
		o.MaxFileBytes = MaxFileBytes
	}
	if o.MaxFiles <= 0 || o.MaxFiles > MaxFiles {
		o.MaxFiles = MaxFiles
	}
	if o.MaxCompressionRatio <= 0 || o.MaxCompressionRatio > MaxCompressionRatio {
		o.MaxCompressionRatio = MaxCompressionRatio
	}
	if o.RatioCheckMinBytes <= 0 {
		o.RatioCheckMinBytes = RatioCheckMinBytes
	}
	return o
}

// Entry represents a validated file entry from a ZIP archive.
type Entry struct {
	RelPath     string
	ContentType string
	SizeHint    int64
}

// EntryHandler consumes a validated file's stream directly (e.g. into CAS without temp extraction dirs).
type EntryHandler func(entry Entry, r io.Reader) error

// ExtractStats summarizes a completed extraction.
type ExtractStats struct {
	FileCount      int
	TotalBytes     int64
	SkippedJunk    int
	StrippedPrefix string
}

type validatedEntry struct {
	file    *zip.File
	relPath string
}

// Extract validates and streams all regular file entries from a ZIP archive, defending against
// Zip-Slip, symlink escapes, Zip Bombs, and forbidden sensitive files.
func Extract(r io.ReaderAt, archiveSize int64, opts ExtractOptions, handler EntryHandler) (*ExtractStats, error) {
	opts = opts.normalize()

	if archiveSize < 0 {
		return nil, domain.NewError(domain.ErrInvalidRequest, "archive size must be non-negative")
	}
	if archiveSize > opts.MaxArchiveBytes {
		return nil, domain.NewError(domain.ErrPayloadTooLarge, fmt.Sprintf("archive exceeds maximum size of %d bytes", opts.MaxArchiveBytes))
	}

	zr, err := zip.NewReader(r, archiveSize)
	if err != nil {
		return nil, domain.WrapError(domain.ErrArchiveUnsafe, "invalid or corrupted zip archive", err)
	}

	stats := &ExtractStats{}
	var candidates []validatedEntry

	// Pass 1: validate every entry path, file mode, junk/blacklist rules, and count limits.
	for _, f := range zr.File {
		name := f.Name
		if name == "" {
			continue
		}
		// Reject backslashes, drive letters, leading slash, null bytes, or traversal BEFORE directory check.
		if strings.ContainsRune(name, '\\') {
			return nil, domain.NewError(domain.ErrArchiveUnsafe, fmt.Sprintf("zip entry contains backslash: %q", name))
		}
		if strings.HasPrefix(name, "/") {
			return nil, domain.NewError(domain.ErrArchiveUnsafe, fmt.Sprintf("zip entry has absolute path: %q", name))
		}

		isDir := f.FileInfo().IsDir() || strings.HasSuffix(name, "/")
		trimmed := strings.TrimSuffix(name, "/")
		if trimmed == "" {
			continue
		}

		// Validate path syntax strictly.
		cleanRel, err := safepath.CleanRelPath(trimmed)
		if err != nil {
			return nil, domain.NewError(domain.ErrArchiveUnsafe, fmt.Sprintf("unsafe zip entry path %q: %v", name, err))
		}

		// Skip OS junk (e.g., __MACOSX/, .DS_Store, Thumbs.db)
		if safepath.IsDefaultJunk(cleanRel) {
			if !isDir {
				stats.SkippedJunk++
			}
			continue
		}

		// Check symlinks and non-regular special modes.
		mode := f.Mode()
		if mode&os.ModeSymlink != 0 {
			return nil, domain.NewError(domain.ErrArchiveUnsafe, fmt.Sprintf("zip archive contains forbidden symlink: %q", cleanRel))
		}
		if isDir {
			// Still check if a directory is a hard-forbidden dir like .git/
			if safepath.IsHardForbidden(cleanRel) {
				if opts.SkipForbidden {
					continue
				}
				return nil, domain.NewError(domain.ErrForbiddenFile, fmt.Sprintf("archive contains forbidden directory: %q", cleanRel))
			}
			continue
		}
		if mode&os.ModeType != 0 {
			return nil, domain.NewError(domain.ErrArchiveUnsafe, fmt.Sprintf("zip archive contains non-regular file: %q", cleanRel))
		}

		// Enforce security blacklist.
		if safepath.IsHardForbidden(cleanRel) {
			if opts.SkipForbidden {
				continue
			}
			return nil, domain.NewError(domain.ErrForbiddenFile, fmt.Sprintf("archive contains forbidden sensitive file: %q", cleanRel))
		}

		// Header-based quick bomb check before opening stream.
		if f.UncompressedSize64 > uint64(opts.MaxFileBytes) {
			return nil, domain.NewError(domain.ErrPayloadTooLarge, fmt.Sprintf("file %q exceeds single-file limit (%d bytes)", cleanRel, opts.MaxFileBytes))
		}
		if err := checkRatio(int64(f.UncompressedSize64), int64(f.CompressedSize64), opts, cleanRel); err != nil {
			return nil, err
		}

		candidates = append(candidates, validatedEntry{
			file:    f,
			relPath: cleanRel,
		})
		if len(candidates) > opts.MaxFiles {
			return nil, domain.NewError(domain.ErrFileCountExceeded, fmt.Sprintf("archive exceeds maximum file count (%d)", opts.MaxFiles))
		}
	}

	// Optionally strip a single common top-level wrapper directory.
	if opts.StripSingleRootDir && len(candidates) > 0 {
		if prefix := detectSingleRootPrefix(candidates); prefix != "" {
			stats.StrippedPrefix = prefix
			for i := range candidates {
				stripped := strings.TrimPrefix(candidates[i].relPath, prefix+"/")
				if err := domain.ValidateRelPath(stripped); err != nil {
					return nil, domain.NewError(domain.ErrArchiveUnsafe, fmt.Sprintf("unsafe path after stripping prefix: %q", stripped))
				}
				if safepath.IsHardForbidden(stripped) {
					if !opts.SkipForbidden {
						return nil, domain.NewError(domain.ErrForbiddenFile, fmt.Sprintf("archive contains forbidden sensitive file: %q", stripped))
					}
				}
				candidates[i].relPath = stripped
			}
		}
	}

	// Detect duplicate rel_paths after normalization/stripping.
	seenPaths := make(map[string]struct{}, len(candidates))
	for _, c := range candidates {
		if _, dup := seenPaths[c.relPath]; dup {
			return nil, domain.NewError(domain.ErrArchiveUnsafe, fmt.Sprintf("duplicate entry path in archive: %q", c.relPath))
		}
		seenPaths[c.relPath] = struct{}{}
	}

	// Pass 2: stream each file with strict byte-level enforcement against spoofed ZIP headers.
	var totalWritten int64
	for _, c := range candidates {
		rc, err := c.file.Open()
		if err != nil {
			return nil, domain.WrapError(domain.ErrArchiveUnsafe, fmt.Sprintf("failed to open zip entry %q", c.relPath), err)
		}

		remainingTotal := opts.MaxTotalUncompressedBytes - totalWritten
		if remainingTotal < 0 {
			_ = rc.Close()
			return nil, domain.NewError(domain.ErrPayloadTooLarge, fmt.Sprintf("archive uncompressed size exceeds limit (%d bytes)", opts.MaxTotalUncompressedBytes))
		}

		cr := &countingLimitReader{
			r:              rc,
			maxFileBytes:   opts.MaxFileBytes,
			remainingTotal: remainingTotal,
			compressedSize: int64(c.file.CompressedSize64),
			opts:           opts,
			relPath:        c.relPath,
		}

		entry := Entry{
			RelPath:     c.relPath,
			ContentType: mimeutil.DetectContentType(c.relPath),
			SizeHint:    int64(c.file.UncompressedSize64),
		}

		var handlerErr error
		if handler != nil {
			handlerErr = handler(entry, cr)
		} else {
			_, handlerErr = io.Copy(io.Discard, cr)
		}
		// Drain up to 1 byte more only if handler succeeded without reading full stream,
		// so size/ratio checks always apply even if a caller didn't drain to EOF.
		if handlerErr == nil && !cr.eof {
			_, handlerErr = io.Copy(io.Discard, cr)
		}
		closeErr := rc.Close()

		if cr.limitErr != nil {
			return nil, cr.limitErr
		}
		if handlerErr != nil {
			return nil, handlerErr
		}
		if closeErr != nil {
			return nil, domain.WrapError(domain.ErrArchiveUnsafe, fmt.Sprintf("failed to close zip entry %q", c.relPath), closeErr)
		}

		totalWritten += cr.readBytes
		stats.FileCount++
		stats.TotalBytes = totalWritten
	}

	return stats, nil
}

type countingLimitReader struct {
	r              io.Reader
	readBytes      int64
	maxFileBytes   int64
	remainingTotal int64
	compressedSize int64
	opts           ExtractOptions
	relPath        string
	eof            bool
	limitErr       error
}

func (c *countingLimitReader) Read(p []byte) (int, error) {
	if c.limitErr != nil {
		return 0, c.limitErr
	}
	n, err := c.r.Read(p)
	if n > 0 {
		c.readBytes += int64(n)
		if c.readBytes > c.maxFileBytes {
			c.limitErr = domain.NewError(domain.ErrPayloadTooLarge, fmt.Sprintf("file %q exceeds single-file limit (%d bytes)", c.relPath, c.maxFileBytes))
			return 0, c.limitErr
		}
		if c.readBytes > c.remainingTotal {
			c.limitErr = domain.NewError(domain.ErrPayloadTooLarge, fmt.Sprintf("archive total uncompressed size exceeds limit (%d bytes)", c.opts.MaxTotalUncompressedBytes))
			return 0, c.limitErr
		}
		if ratioErr := checkRatio(c.readBytes, c.compressedSize, c.opts, c.relPath); ratioErr != nil {
			c.limitErr = ratioErr
			return 0, c.limitErr
		}
	}
	if err == io.EOF {
		c.eof = true
	}
	return n, err
}

func checkRatio(uncompressed, compressed int64, opts ExtractOptions, relPath string) error {
	if uncompressed <= opts.RatioCheckMinBytes {
		return nil
	}
	if compressed <= 0 {
		return domain.NewError(domain.ErrArchiveUnsafe, fmt.Sprintf("suspicious zip compression ratio on %q (possible zip bomb)", relPath))
	}
	ratio := float64(uncompressed) / float64(compressed)
	if ratio > opts.MaxCompressionRatio {
		return domain.NewError(domain.ErrArchiveUnsafe, fmt.Sprintf("zip compression ratio %.1f:1 on %q exceeds %.1f:1 limit (possible zip bomb)", ratio, relPath, opts.MaxCompressionRatio))
	}
	return nil
}

func detectSingleRootPrefix(entries []validatedEntry) string {
	var common string
	for _, e := range entries {
		idx := strings.IndexByte(e.relPath, '/')
		if idx <= 0 {
			// At least one file sits at the root level -> no wrapper directory.
			return ""
		}
		top := e.relPath[:idx]
		if common == "" {
			common = top
		} else if common != top {
			return ""
		}
	}
	return common
}
