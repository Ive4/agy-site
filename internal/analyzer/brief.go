package analyzer

import (
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/devsite/devsite/internal/domain"
)

// CompileSpecBrief compiles a project's overview, PRD, page tree, shipped markdown docs, online page specs,
// numbered spec annotations, and threaded review discussions into a structured SpecBrief + SPECS.md Markdown.
func CompileSpecBrief(
	project domain.Project,
	version *domain.Version,
	siteMap *SiteMap,
	shippedDocs map[string]string,
	pageSpecs []domain.PageSpec,
	comments []domain.Comment,
) *SpecBrief {
	status := string(project.DemandStatus)
	if status == "" {
		status = string(domain.DemandDraft)
	}
	brief := &SpecBrief{
		ProjectSlug:  project.Slug,
		ProjectName:  project.Name,
		DemandStatus: status,
		Folder:       project.Folder,
		Tags:         project.Tags,
		GeneratedAt:  time.Now().UTC(),
		ProjectPRD:   strings.TrimSpace(project.SpecMarkdown),
		Pages:        make([]SpecBriefPage, 0),
	}
	if version != nil {
		brief.VersionNum = version.VersionNum
		brief.VersionLabel = version.Label
	}
	if siteMap != nil {
		brief.DesignTokens = siteMap.DesignTokens
	}

	// Index online page specs and shipped docs by normalized path.
	onlineByPath := make(map[string]domain.PageSpec, len(pageSpecs))
	for _, ps := range pageSpecs {
		onlineByPath[normalizeRelPath(ps.PagePath)] = ps
	}
	normDocs := make(map[string]string, len(shippedDocs))
	for p, content := range shippedDocs {
		normDocs[normalizeRelPath(p)] = content
	}

	// Group comments into top-level pins and replies by parent ID.
	repliesByParent := make(map[string][]domain.Comment)
	topByPage := make(map[string][]domain.Comment)
	for _, c := range comments {
		if c.ParentID != nil && *c.ParentID != "" {
			repliesByParent[*c.ParentID] = append(repliesByParent[*c.ParentID], c)
			continue
		}
		p := normalizeRelPath(c.PagePath)
		topByPage[p] = append(topByPage[p], c)
	}
	for pid := range repliesByParent {
		sort.Slice(repliesByParent[pid], func(i, j int) bool {
			return repliesByParent[pid][i].CreatedAt.Before(repliesByParent[pid][j].CreatedAt)
		})
	}

	// Collect ordered list of pages from siteMap + any extra paths with online specs or comments.
	pageOrder := make([]string, 0)
	seen := make(map[string]bool)
	pageMeta := make(map[string]PageEntry)
	if siteMap != nil {
		for _, pe := range siteMap.Pages {
			rel := normalizeRelPath(pe.RelPath)
			if !seen[rel] {
				seen[rel] = true
				pageOrder = append(pageOrder, rel)
				pageMeta[rel] = pe
			}
		}
	}

	extraPaths := make([]string, 0)
	for p := range onlineByPath {
		if p != "" && !seen[p] {
			seen[p] = true
			extraPaths = append(extraPaths, p)
		}
	}
	for p := range topByPage {
		if !seen[p] {
			seen[p] = true
			extraPaths = append(extraPaths, p)
		}
	}
	sort.Strings(extraPaths)
	pageOrder = append(pageOrder, extraPaths...)

	usedDocs := make(map[string]bool)
	for _, p := range pageOrder {
		sp := SpecBriefPage{
			PagePath: p,
		}
		if pe, ok := pageMeta[p]; ok {
			sp.Title = pe.Title
			if sp.Title == "" {
				sp.Title = pe.H1
			}
			sp.Group = pe.Group
			sp.IsEntry = pe.IsEntry
		}
		if ps, ok := onlineByPath[p]; ok {
			sp.OnlineSpec = strings.TrimSpace(ps.SpecMarkdown)
			if sp.Title == "" && ps.Title != "" {
				sp.Title = ps.Title
			}
		} else if sp.IsEntry {
			if ps, ok := onlineByPath[""]; ok {
				sp.OnlineSpec = strings.TrimSpace(ps.SpecMarkdown)
				if sp.Title == "" && ps.Title != "" {
					sp.Title = ps.Title
				}
			}
		}
		if docPath, docContent := matchShippedDoc(p, sp.IsEntry, normDocs, usedDocs); docPath != "" {
			sp.ShippedDocPath = docPath
			sp.ShippedDoc = strings.TrimSpace(docContent)
			usedDocs[docPath] = true
		}

		tops := topByPage[p]
		sort.Slice(tops, func(i, j int) bool {
			if tops[i].PinNumber != tops[j].PinNumber {
				if tops[i].PinNumber == 0 {
					return false
				}
				if tops[j].PinNumber == 0 {
					return true
				}
				return tops[i].PinNumber < tops[j].PinNumber
			}
			return tops[i].CreatedAt.Before(tops[j].CreatedAt)
		})
		for _, c := range tops {
			if c.Kind == domain.CommentKindSpec {
				sp.SpecPins = append(sp.SpecPins, c)
				brief.TotalSpecs++
			} else {
				sp.ReviewThreads = append(sp.ReviewThreads, c)
				brief.TotalReviews++
			}
		}
		brief.Pages = append(brief.Pages, sp)
	}

	brief.Markdown = renderSpecBriefMarkdown(brief, siteMap, normDocs, usedDocs, repliesByParent)
	return brief
}

func matchShippedDoc(pagePath string, isEntry bool, docs map[string]string, used map[string]bool) (string, string) {
	if len(docs) == 0 {
		return "", ""
	}
	dir := path.Dir(pagePath)
	base := path.Base(pagePath)
	stem := strings.TrimSuffix(base, path.Ext(base))

	candidates := []string{}
	if dir != "." && dir != "" {
		candidates = append(candidates,
			path.Join(dir, stem+".md"),
			path.Join(dir, stem+".spec.md"),
		)
	}
	candidates = append(candidates,
		stem+".md",
		stem+".spec.md",
		path.Join("docs", stem+".md"),
		path.Join("specs", stem+".md"),
	)
	if isEntry {
		candidates = append(candidates, "SPEC.md", "SPECS.md", "PRD.md", "README.md", "docs/README.md")
	}

	for _, cand := range candidates {
		norm := normalizeRelPath(cand)
		if used[norm] {
			continue
		}
		if content, ok := docs[norm]; ok {
			return norm, content
		}
	}
	return "", ""
}

func renderSpecBriefMarkdown(
	brief *SpecBrief,
	siteMap *SiteMap,
	docs map[string]string,
	usedDocs map[string]bool,
	repliesByParent map[string][]domain.Comment,
) string {
	var b strings.Builder
	title := brief.ProjectName
	if title == "" {
		title = brief.ProjectSlug
	}
	fmt.Fprintf(&b, "# %s — Specification Brief\n\n", title)

	// 1. Project Overview & Demand Status
	b.WriteString("## 1. Project Overview\n\n")
	fmt.Fprintf(&b, "- **Slug**: `%s`\n", brief.ProjectSlug)
	fmt.Fprintf(&b, "- **Demand Status**: `%s`\n", brief.DemandStatus)
	if brief.Folder != "" {
		fmt.Fprintf(&b, "- **Folder**: %s\n", brief.Folder)
	}
	if len(brief.Tags) > 0 {
		fmt.Fprintf(&b, "- **Tags**: %s\n", strings.Join(brief.Tags, ", "))
	}
	if brief.VersionNum > 0 {
		if brief.VersionLabel != "" {
			fmt.Fprintf(&b, "- **Version**: v%d (%s)\n", brief.VersionNum, brief.VersionLabel)
		} else {
			fmt.Fprintf(&b, "- **Version**: v%d\n", brief.VersionNum)
		}
	}
	fmt.Fprintf(&b, "- **Specs**: %d | **Review Threads**: %d\n\n", brief.TotalSpecs, brief.TotalReviews)

	// 2. Project PRD
	if brief.ProjectPRD != "" {
		b.WriteString("## 2. Project PRD\n\n")
		b.WriteString(brief.ProjectPRD)
		b.WriteString("\n\n")
	}

	// 3. Page Tree
	b.WriteString("## 3. Page Tree\n\n")
	if len(brief.Pages) == 0 {
		b.WriteString("_No pages discovered._\n\n")
	} else {
		for _, p := range brief.Pages {
			label := p.PagePath
			if label == "" {
				label = "/"
			}
			entry := ""
			if p.IsEntry {
				entry = " (entry)"
			}
			titlePart := ""
			if p.Title != "" {
				titlePart = " — " + p.Title
			}
			fmt.Fprintf(&b, "- `%s`%s%s (%d specs, %d reviews)\n", label, entry, titlePart, len(p.SpecPins), len(p.ReviewThreads))
		}
		b.WriteString("\n")
	}

	// 4. Per-Page Specs
	b.WriteString("## 4. Per-Page Specifications\n\n")
	for _, p := range brief.Pages {
		if p.ShippedDoc == "" && p.OnlineSpec == "" && len(p.SpecPins) == 0 && len(p.ReviewThreads) == 0 {
			continue
		}
		heading := p.PagePath
		if heading == "" {
			heading = "/"
		}
		if p.Title != "" {
			fmt.Fprintf(&b, "### `%s` — %s\n\n", heading, p.Title)
		} else {
			fmt.Fprintf(&b, "### `%s`\n\n", heading)
		}
		if p.ShippedDoc != "" {
			fmt.Fprintf(&b, "#### Shipped Spec (`%s`)\n\n%s\n\n", p.ShippedDocPath, p.ShippedDoc)
		}
		if p.OnlineSpec != "" {
			b.WriteString("#### Online Page Spec\n\n")
			b.WriteString(p.OnlineSpec)
			b.WriteString("\n\n")
		}
		if len(p.SpecPins) > 0 {
			b.WriteString("#### Spec Annotations\n\n")
			for _, c := range p.SpecPins {
				writeCommentThread(&b, c, repliesByParent[c.ID])
			}
			b.WriteString("\n")
		}
		if len(p.ReviewThreads) > 0 {
			b.WriteString("#### Review Discussions\n\n")
			for _, c := range p.ReviewThreads {
				writeCommentThread(&b, c, repliesByParent[c.ID])
			}
			b.WriteString("\n")
		}
	}

	// 5. Unmatched Shipped Docs
	unmatched := make([]string, 0)
	for p := range docs {
		if !usedDocs[p] && strings.TrimSpace(docs[p]) != "" {
			unmatched = append(unmatched, p)
		}
	}
	sort.Strings(unmatched)
	if len(unmatched) > 0 {
		b.WriteString("## 5. Additional Shipped Docs\n\n")
		for _, p := range unmatched {
			fmt.Fprintf(&b, "### `%s`\n\n%s\n\n", p, strings.TrimSpace(docs[p]))
		}
	}

	// 6. Design Tokens summary
	if siteMap != nil && (len(siteMap.DesignTokens.Variables) > 0 || len(siteMap.DesignTokens.Colors) > 0 || len(siteMap.DesignTokens.Fonts) > 0) {
		b.WriteString("## 6. Design Tokens\n\n")
		if len(siteMap.DesignTokens.Variables) > 0 {
			b.WriteString("**CSS Variables:**\n")
			limit := len(siteMap.DesignTokens.Variables)
			if limit > 30 {
				limit = 30
			}
			for _, v := range siteMap.DesignTokens.Variables[:limit] {
				fmt.Fprintf(&b, "- `%s`: `%s`\n", v.Name, v.Value)
			}
			b.WriteString("\n")
		}
		if len(siteMap.DesignTokens.Colors) > 0 {
			fmt.Fprintf(&b, "**Top Colors:** %s\n\n", strings.Join(siteMap.DesignTokens.Colors, ", "))
		}
		if len(siteMap.DesignTokens.Fonts) > 0 {
			fmt.Fprintf(&b, "**Font Families:** %s\n\n", strings.Join(siteMap.DesignTokens.Fonts, "; "))
		}
	}

	return strings.TrimRight(b.String(), "\n") + "\n"
}

func writeCommentThread(b *strings.Builder, c domain.Comment, replies []domain.Comment) {
	pin := ""
	if c.PinNumber > 0 {
		pin = fmt.Sprintf("#%d ", c.PinNumber)
	}
	cat := string(c.Category)
	if cat == "" {
		cat = string(domain.CommentCategoryGeneral)
	}
	meta := []string{fmt.Sprintf("[%s]", cat)}
	if c.AnchorLabel != "" {
		meta = append(meta, "@"+c.AnchorLabel)
	}
	if c.Persistent {
		meta = append(meta, "[persistent]")
	}
	if c.Resolved {
		meta = append(meta, "[resolved]")
	}
	role := string(c.AuthorRole)
	if role == "" {
		role = string(domain.AuthorRoleReviewer)
	}
	fmt.Fprintf(b, "- **%s%s** (%s, %s): %s\n", pin, strings.Join(meta, " "), c.AuthorName, role, strings.TrimSpace(c.Body))
	for _, r := range replies {
		rRole := string(r.AuthorRole)
		if rRole == "" {
			rRole = string(domain.AuthorRoleReviewer)
		}
		fmt.Fprintf(b, "  - Reply (%s, %s): %s\n", r.AuthorName, rRole, strings.TrimSpace(r.Body))
	}
}
