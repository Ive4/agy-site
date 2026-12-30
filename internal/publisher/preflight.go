package publisher

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/devsite/devsite/internal/domain"
	"github.com/devsite/devsite/internal/pkg/mimeutil"
	"github.com/devsite/devsite/internal/pkg/safepath"
)

const (
	MaxFileBytes           int64 = 50 * 1024 * 1024  // 50 MiB
	WarnFileBytes          int64 = 20 * 1024 * 1024  // 20 MiB
	MaxTotalBytes          int64 = 200 * 1024 * 1024 // 200 MiB
	WarnTotalBytes         int64 = 100 * 1024 * 1024 // 100 MiB
	MaxFiles               int   = 5000
	WarnFiles              int   = 3000
	SecretScanMaxFileBytes int64 = 2 * 1024 * 1024 // 2 MiB
)

// PreflightWarning represents a preflight alert or blocking error.
type PreflightWarning struct {
	Code    string `json:"code"`
	Level   string `json:"level"` // "warn" | "error"
	Path    string `json:"path,omitempty"`
	Message string `json:"message"`
}

// PreflightOptions controls preflight verification limits and strictness.
type PreflightOptions struct {
	EntryPath      string
	Strict         bool  // If true, warnings also block publish
	BlockOnSecrets bool  // If true, hardcoded secret detection blocks publish
	MaxFileBytes   int64 // Optional override (capped at MaxFileBytes)
	MaxTotalBytes  int64 // Optional override (capped at MaxTotalBytes)
	MaxFiles       int   // Optional override (capped at MaxFiles)
}

// PreflightResult aggregates non-blocking warnings produced during preflight.
type PreflightResult struct {
	Warnings []PreflightWarning
}

var (
	// Absolute root asset paths in HTML/CSS: src="/...", href="/...", url(/...) excluding // and #.
	reHTMLAbsAttr = regexp.MustCompile(`(?i)\b(?:src|href)\s*=\s*["'](/[^/"'#][^"']*)["']`)
	reCSSAbsURL   = regexp.MustCompile(`(?i)\burl\(\s*["']?(/[^/"')#][^"')]*?)["']?\s*\)`)

	// Plaintext HTTP subresources in HTML (excluding localhost/127.0.0.1/w3.org XML namespaces).
	reHTMLMixedHTTP = regexp.MustCompile(`(?i)\b(?:src|href)\s*=\s*["'](http://[^"']+)["']`)

	// High-confidence hardcoded secret patterns.
	secretPatterns = []struct {
		name string
		re   *regexp.Regexp
	}{
		{"DevSite API Token", regexp.MustCompile(`dsk_[a-fA-F0-9]{24,}`)},
		{"Private Key Block", regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)},
		{"AWS Access Key", regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)},
		{"GitHub Personal Access Token", regexp.MustCompile(`\bghp_[A-Za-z0-9]{36}\b`)},
		{"Live Secret Key", regexp.MustCompile(`\bsk_live_[A-Za-z0-9]{16,}\b`)},
		{"API Secret Key Prefix", regexp.MustCompile(`\bsk-(?:proj-)?[A-Za-z0-9_-]{20,}\b`)},
	}
)

// RunPreflight performs offline static checks on a ScanResult before making any remote network calls.
func RunPreflight(ctx context.Context, scan *ScanResult, opts PreflightOptions) (*PreflightResult, error) {
	if scan == nil {
		return nil, domain.NewError(domain.ErrInvalidRequest, "scan result is nil")
	}

	maxFile := opts.MaxFileBytes
	if maxFile <= 0 || maxFile > MaxFileBytes {
		maxFile = MaxFileBytes
	}
	maxTotal := opts.MaxTotalBytes
	if maxTotal <= 0 || maxTotal > MaxTotalBytes {
		maxTotal = MaxTotalBytes
	}
	maxFiles := opts.MaxFiles
	if maxFiles <= 0 || maxFiles > MaxFiles {
		maxFiles = MaxFiles
	}

	res := &PreflightResult{}

	// 1. Check file count limits.
	if len(scan.Files) == 0 {
		return res, domain.NewError(domain.ErrPreflightBlocked, "no publishable files found after scanning")
	}
	if len(scan.Files) > maxFiles {
		return res, domain.NewError(domain.ErrFileCountExceeded, fmt.Sprintf("file count %d exceeds maximum allowed limit (%d)", len(scan.Files), maxFiles))
	}
	if len(scan.Files) > WarnFiles {
		res.Warnings = append(res.Warnings, PreflightWarning{
			Code:    "WARN_HIGH_FILE_COUNT",
			Level:   "warn",
			Message: fmt.Sprintf("bundle contains %d files (hard limit %d)", len(scan.Files), maxFiles),
		})
	}

	// 2. Check entry file existence, hard-forbidden double check, and size limits.
	entryFound := false
	var totalBytes int64
	for _, f := range scan.Files {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if safepath.IsHardForbidden(f.RelPath) {
			return res, domain.NewError(domain.ErrForbiddenFile, fmt.Sprintf("forbidden sensitive file %q blocked by preflight", f.RelPath))
		}
		if f.RelPath == opts.EntryPath {
			if f.SizeBytes <= 0 {
				return res, domain.NewError(domain.ErrPreflightBlocked, fmt.Sprintf("entry file %q is empty", opts.EntryPath))
			}
			entryFound = true
		}
		if f.SizeBytes > maxFile {
			return res, domain.NewError(domain.ErrPayloadTooLarge, fmt.Sprintf("file %q (%d bytes) exceeds single-file limit (%d bytes)", f.RelPath, f.SizeBytes, maxFile))
		}
		if f.SizeBytes > WarnFileBytes {
			res.Warnings = append(res.Warnings, PreflightWarning{
				Code:    "WARN_LARGE_FILE",
				Level:   "warn",
				Path:    f.RelPath,
				Message: fmt.Sprintf("large file %q (%.1f MiB; hard limit %.0f MiB)", f.RelPath, float64(f.SizeBytes)/(1024*1024), float64(maxFile)/(1024*1024)),
			})
		}
		totalBytes += f.SizeBytes
	}

	if opts.EntryPath == "" || !entryFound {
		return res, domain.NewError(domain.ErrPreflightBlocked, fmt.Sprintf("entry file %q not found in scanned files", opts.EntryPath))
	}

	if totalBytes > maxTotal {
		return res, domain.NewError(domain.ErrPayloadTooLarge, fmt.Sprintf("total bundle size (%d bytes) exceeds maximum limit (%d bytes)", totalBytes, maxTotal))
	}
	if totalBytes > WarnTotalBytes {
		res.Warnings = append(res.Warnings, PreflightWarning{
			Code:    "WARN_LARGE_BUNDLE",
			Level:   "warn",
			Message: fmt.Sprintf("large total bundle size (%.1f MiB; hard limit %.0f MiB)", float64(totalBytes)/(1024*1024), float64(maxTotal)/(1024*1024)),
		})
	}

	// 3. Static content scanning on text-like files (<= 2 MiB): absolute paths, mixed content, hardcoded secrets.
	var secretHitPaths []string
	for _, f := range scan.Files {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if !mimeutil.IsTextLike(f.RelPath) || f.SizeBytes > SecretScanMaxFileBytes || f.AbsPath == "" {
			continue
		}
		raw, err := os.ReadFile(f.AbsPath)
		if err != nil {
			continue
		}
		text := string(raw)
		ext := strings.ToLower(filepath.Ext(f.RelPath))

		// Absolute root asset path detection (non-blocking warning).
		if ext == ".html" || ext == ".htm" {
			if m := reHTMLAbsAttr.FindStringSubmatch(text); len(m) >= 2 {
				res.Warnings = append(res.Warnings, PreflightWarning{
					Code:    "WARN_ABS_ASSET_PATH",
					Level:   "warn",
					Path:    f.RelPath,
					Message: fmt.Sprintf("absolute root asset path %q detected; consider relative './' paths for single-domain /raw/ fallback compatibility", m[1]),
				})
			}
			if m := reHTMLMixedHTTP.FindStringSubmatch(text); len(m) >= 2 {
				u := strings.ToLower(m[1])
				if !strings.HasPrefix(u, "http://localhost") &&
					!strings.HasPrefix(u, "http://127.0.0.1") &&
					!strings.HasPrefix(u, "http://www.w3.org/") {
					res.Warnings = append(res.Warnings, PreflightWarning{
						Code:    "WARN_MIXED_CONTENT",
						Level:   "warn",
						Path:    f.RelPath,
						Message: fmt.Sprintf("plaintext http:// external resource detected in %q; HTTPS viewers may block mixed content", f.RelPath),
					})
				}
			}
		} else if ext == ".css" {
			if m := reCSSAbsURL.FindStringSubmatch(text); len(m) >= 2 {
				res.Warnings = append(res.Warnings, PreflightWarning{
					Code:    "WARN_ABS_ASSET_PATH",
					Level:   "warn",
					Path:    f.RelPath,
					Message: fmt.Sprintf("absolute root CSS url(%q) detected; consider relative paths for single-domain /raw/ fallback compatibility", m[1]),
				})
			}
		}

		// Hardcoded secret prefix detection (never echo actual secret value).
		for _, sp := range secretPatterns {
			if sp.re.MatchString(text) {
				level := "warn"
				if opts.BlockOnSecrets {
					level = "error"
				}
				res.Warnings = append(res.Warnings, PreflightWarning{
					Code:    "WARN_HARDCODED_SECRET",
					Level:   level,
					Path:    f.RelPath,
					Message: fmt.Sprintf("potential hardcoded secret (%s) detected in %q; remove credentials before sharing publicly", sp.name, f.RelPath),
				})
				secretHitPaths = append(secretHitPaths, f.RelPath)
				break
			}
		}
	}

	if opts.BlockOnSecrets && len(secretHitPaths) > 0 {
		return res, domain.NewError(domain.ErrPreflightBlocked, fmt.Sprintf("hardcoded secret detected in %s", strings.Join(secretHitPaths, ", ")))
	}
	if opts.Strict && len(res.Warnings) > 0 {
		return res, domain.NewError(domain.ErrPreflightBlocked, fmt.Sprintf("preflight strict mode blocked due to %d warning(s)", len(res.Warnings)))
	}

	return res, nil
}
