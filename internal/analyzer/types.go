package analyzer

import (
	"context"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

// ReadBlobFunc retrieves the raw content of a CAS blob by its lowercase hex SHA-256 digest.
type ReadBlobFunc func(ctx context.Context, sha256 string) ([]byte, error)

// SiteMap summarizes all pages, shipped markdown docs, assets, and design tokens in a version.
type SiteMap struct {
	EntryPath    string       `json:"entry_path"`
	Pages        []PageEntry  `json:"pages"`
	Docs         []DocEntry   `json:"docs"`
	Assets       []AssetEntry `json:"assets"`
	DesignTokens DesignTokens `json:"design_tokens"`
}

// PageEntry describes an HTML page discovered inside a prototype version.
type PageEntry struct {
	RelPath   string           `json:"rel_path"`
	Title     string           `json:"title,omitempty"`
	H1        string           `json:"h1,omitempty"`
	Group     string           `json:"group"`
	IsEntry   bool             `json:"is_entry"`
	SizeBytes int64            `json:"size_bytes"`
	SHA256    string           `json:"sha256"`
	PageSpec  *domain.PageSpec `json:"page_spec,omitempty"`
}

// DocEntry describes a shipped Markdown document inside a prototype version.
type DocEntry struct {
	RelPath   string `json:"rel_path"`
	Title     string `json:"title,omitempty"`
	SizeBytes int64  `json:"size_bytes"`
	SHA256    string `json:"sha256"`
}

// AssetEntry describes a static asset (image, svg, font, media, pdf) in a prototype version.
type AssetEntry struct {
	RelPath     string `json:"rel_path"`
	ContentType string `json:"content_type"`
	SizeBytes   int64  `json:"size_bytes"`
	SHA256      string `json:"sha256"`
}

// CSSVar represents a CSS custom property declaration.
type CSSVar struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// DesignTokens holds aggregated visual tokens extracted from CSS and inline style blocks.
type DesignTokens struct {
	Variables []CSSVar `json:"variables,omitempty"`
	Colors    []string `json:"colors,omitempty"`
	Fonts     []string `json:"fonts,omitempty"`
	Truncated bool     `json:"truncated,omitempty"`
}

// Heading represents an HTML heading element (h1-h6).
type Heading struct {
	Level int    `json:"level"`
	Text  string `json:"text"`
}

// LinkItem represents a hyperlink extracted from a page.
type LinkItem struct {
	Text string `json:"text"`
	Href string `json:"href"`
}

// FormField represents an input, select, or textarea control extracted from a page.
type FormField struct {
	Tag         string `json:"tag"`
	Type        string `json:"type,omitempty"`
	Name        string `json:"name,omitempty"`
	Label       string `json:"label,omitempty"`
	Placeholder string `json:"placeholder,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

// PageInspection provides an AI-friendly structured outline of a single HTML page.
type PageInspection struct {
	RelPath       string       `json:"rel_path"`
	Title         string       `json:"title,omitempty"`
	Headings      []Heading    `json:"headings,omitempty"`
	Links         []LinkItem   `json:"links,omitempty"`
	Forms         []FormField  `json:"forms,omitempty"`
	Buttons       []string     `json:"buttons,omitempty"`
	TextSummary   string       `json:"text_summary"`
	DesignTokens  DesignTokens `json:"design_tokens"`
	SourceSize    int          `json:"source_size"`
	SourceSnippet string       `json:"source_snippet,omitempty"`
}

// VersionDiff summarizes file and annotation changes between two versions.
type VersionDiff struct {
	FromVersionNum int                `json:"from_version_num"`
	ToVersionNum   int                `json:"to_version_num"`
	Summary        DiffSummary        `json:"summary"`
	Files          []FileDiffEntry    `json:"files"`
	Comments       CommentDiffSummary `json:"comments"`
}

// DiffSummary counts files by diff status.
type DiffSummary struct {
	Added     int `json:"added"`
	Modified  int `json:"modified"`
	Removed   int `json:"removed"`
	Unchanged int `json:"unchanged"`
}

// FileDiffEntry describes a single file's change between two versions.
type FileDiffEntry struct {
	RelPath     string `json:"rel_path"`
	Status      string `json:"status"` // added, modified, removed, unchanged
	Role        string `json:"role"`   // page, doc, style, script, asset, other
	OldSize     int64  `json:"old_size,omitempty"`
	NewSize     int64  `json:"new_size,omitempty"`
	OldSHA256   string `json:"old_sha256,omitempty"`
	NewSHA256   string `json:"new_sha256,omitempty"`
	UnifiedDiff string `json:"unified_diff,omitempty"`
	DiffTrunc   bool   `json:"diff_truncated,omitempty"`
	DiffNote    string `json:"diff_note,omitempty"`
}

// CommentDiffSummary summarizes spec and review annotation changes across two versions.
type CommentDiffSummary struct {
	AddedSpecs       int      `json:"added_specs"`
	ResolvedSpecs    int      `json:"resolved_specs"`
	RemovedSpecs     int      `json:"removed_specs"`
	AddedReviews     int      `json:"added_reviews"`
	ResolvedReviews  int      `json:"resolved_reviews"`
	RemovedReviews   int      `json:"removed_reviews"`
	AddedIDs         []string `json:"added_ids,omitempty"`
	ResolvedIDs      []string `json:"resolved_ids,omitempty"`
	RemovedIDs       []string `json:"removed_ids,omitempty"`
}

// SpecBrief is the compiled product-to-engineering handoff package in JSON and Markdown.
type SpecBrief struct {
	ProjectSlug  string          `json:"project_slug"`
	ProjectName  string          `json:"project_name"`
	DemandStatus string          `json:"demand_status"`
	Folder       string          `json:"folder,omitempty"`
	Tags         []string        `json:"tags,omitempty"`
	VersionNum   int             `json:"version_num,omitempty"`
	VersionLabel string          `json:"version_label,omitempty"`
	GeneratedAt  time.Time       `json:"generated_at"`
	ProjectPRD   string          `json:"project_prd,omitempty"`
	Pages        []SpecBriefPage `json:"pages"`
	DesignTokens DesignTokens    `json:"design_tokens"`
	TotalSpecs   int             `json:"total_specs"`
	TotalReviews int             `json:"total_reviews"`
	Markdown     string          `json:"markdown"`
}

// SpecBriefPage gathers shipped docs, online page specs, and annotations for a single page.
type SpecBriefPage struct {
	PagePath       string           `json:"page_path"`
	Title          string           `json:"title,omitempty"`
	Group          string           `json:"group,omitempty"`
	IsEntry        bool             `json:"is_entry,omitempty"`
	ShippedDocPath string           `json:"shipped_doc_path,omitempty"`
	ShippedDoc     string           `json:"shipped_doc,omitempty"`
	OnlineSpec     string           `json:"online_spec,omitempty"`
	SpecPins       []domain.Comment `json:"spec_pins,omitempty"`
	ReviewThreads  []domain.Comment `json:"review_threads,omitempty"`
}
