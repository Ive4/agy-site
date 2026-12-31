package analyzer

import (
	"context"
	"path"
	"sort"
	"strings"

	"github.com/devsite/devsite/internal/domain"
)

// BuildSiteMap discovers HTML pages, shipped Markdown docs, static assets, and aggregated design tokens
// for a prototype version.
func BuildSiteMap(ctx context.Context, files []domain.VersionFile, readBlob ReadBlobFunc, entryPath string, pageSpecs []domain.PageSpec) (*SiteMap, error) {
	normEntry := normalizeRelPath(entryPath)
	if normEntry == "" {
		normEntry = "index.html"
	}

	specByPath := make(map[string]domain.PageSpec, len(pageSpecs))
	for _, ps := range pageSpecs {
		specByPath[normalizeRelPath(ps.PagePath)] = ps
	}

	sm := &SiteMap{
		EntryPath: normEntry,
		Pages:     make([]PageEntry, 0),
		Docs:      make([]DocEntry, 0),
		Assets:    make([]AssetEntry, 0),
	}

	var cssChunks [][]byte
	cssBudgetLeft := maxTotalCSSBytes

	for _, f := range files {
		rel := normalizeRelPath(f.RelPath)
		ext := strings.ToLower(path.Ext(rel))
		role := classifyFileRole(rel)

		switch role {
		case "page":
			pe := PageEntry{
				RelPath:   rel,
				Group:     pageGroup(rel),
				IsEntry:   rel == normEntry,
				SizeBytes: f.SizeBytes,
				SHA256:    f.SHA256,
			}
			if ps, ok := specByPath[rel]; ok {
				cp := ps
				pe.PageSpec = &cp
			} else if pe.IsEntry {
				if ps, ok := specByPath[""]; ok {
					cp := ps
					pe.PageSpec = &cp
				}
			}
			if readBlob != nil && f.SHA256 != "" && f.SizeBytes <= maxTotalCSSBytes {
				if data, err := readBlob(ctx, f.SHA256); err == nil {
					src := string(data)
					pe.Title, pe.H1 = extractTitleAndH1(src)
					if cssBudgetLeft > 0 {
						for _, inline := range extractInlineStyles(src) {
							if cssBudgetLeft <= 0 {
								break
							}
							b := []byte(inline)
							if len(b) > cssBudgetLeft {
								b = b[:cssBudgetLeft]
							}
							cssChunks = append(cssChunks, b)
							cssBudgetLeft -= len(b)
						}
					}
				}
			}
			sm.Pages = append(sm.Pages, pe)

		case "doc":
			de := DocEntry{
				RelPath:   rel,
				Title:     strings.TrimSuffix(path.Base(rel), path.Ext(rel)),
				SizeBytes: f.SizeBytes,
				SHA256:    f.SHA256,
			}
			if readBlob != nil && f.SHA256 != "" && f.SizeBytes <= 512<<10 {
				if data, err := readBlob(ctx, f.SHA256); err == nil {
					if title := extractMarkdownTitle(string(data)); title != "" {
						de.Title = title
					}
				}
			}
			sm.Docs = append(sm.Docs, de)

		case "style":
			if readBlob != nil && f.SHA256 != "" && ext == ".css" && cssBudgetLeft > 0 {
				if data, err := readBlob(ctx, f.SHA256); err == nil {
					if len(data) > cssBudgetLeft {
						data = data[:cssBudgetLeft]
					}
					cssChunks = append(cssChunks, data)
					cssBudgetLeft -= len(data)
				}
			}

		case "asset":
			sm.Assets = append(sm.Assets, AssetEntry{
				RelPath:     rel,
				ContentType: f.ContentType,
				SizeBytes:   f.SizeBytes,
				SHA256:      f.SHA256,
			})
		}
	}

	sort.Slice(sm.Pages, func(i, j int) bool {
		if sm.Pages[i].IsEntry != sm.Pages[j].IsEntry {
			return sm.Pages[i].IsEntry
		}
		return sm.Pages[i].RelPath < sm.Pages[j].RelPath
	})
	sort.Slice(sm.Docs, func(i, j int) bool {
		return sm.Docs[i].RelPath < sm.Docs[j].RelPath
	})
	sort.Slice(sm.Assets, func(i, j int) bool {
		return sm.Assets[i].RelPath < sm.Assets[j].RelPath
	})

	sm.DesignTokens = extractDesignTokens(cssChunks)
	return sm, nil
}

// InspectPage extracts an AI-friendly structured outline and design tokens from a single HTML page.
func InspectPage(_ context.Context, relPath string, content []byte, relatedCSS [][]byte) (*PageInspection, error) {
	src := string(content)
	title, headings, links, forms, buttons, textSummary := parsePageStructure(src)

	chunks := make([][]byte, 0, len(relatedCSS)+4)
	chunks = append(chunks, relatedCSS...)
	for _, inline := range extractInlineStyles(src) {
		chunks = append(chunks, []byte(inline))
	}

	snippet := truncateRunes(src, maxSourceSnippet)

	return &PageInspection{
		RelPath:       normalizeRelPath(relPath),
		Title:         title,
		Headings:      headings,
		Links:         links,
		Forms:         forms,
		Buttons:       buttons,
		TextSummary:   textSummary,
		DesignTokens:  extractDesignTokens(chunks),
		SourceSize:    len(content),
		SourceSnippet: snippet,
	}, nil
}

func normalizeRelPath(p string) string {
	p = strings.TrimSpace(strings.ReplaceAll(p, "\\", "/"))
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimPrefix(p, "/")
	if p == "." {
		return ""
	}
	return p
}

func pageGroup(rel string) string {
	dir := path.Dir(rel)
	if dir == "." || dir == "" || dir == "/" {
		return "root"
	}
	return dir
}

func classifyFileRole(rel string) string {
	ext := strings.ToLower(path.Ext(rel))
	switch ext {
	case ".html", ".htm":
		return "page"
	case ".md", ".markdown":
		return "doc"
	case ".css":
		return "style"
	case ".js", ".mjs", ".cjs", ".ts":
		return "script"
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".avif", ".svg", ".ico",
		".woff", ".woff2", ".ttf", ".otf", ".eot",
		".mp4", ".webm", ".mp3", ".wav", ".ogg", ".pdf":
		return "asset"
	default:
		return "other"
	}
}
