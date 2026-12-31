package analyzer

import (
	"html"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	maxTotalCSSBytes   = 2 << 20 // 2 MiB aggregate CSS budget
	maxDesignVars      = 120
	maxDesignColors    = 24
	maxDesignFonts     = 16
	maxTextSummaryRune = 4000
	maxSourceSnippet   = 8000
)

var (
	reHTMLComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	reStyleBlock  = regexp.MustCompile(`(?is)<style\b[^>]*>(.*?)</style>`)
	reScriptBlock = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script>`)
	reTitleTag    = regexp.MustCompile(`(?is)<title\b[^>]*>(.*?)</title>`)
	reHeadingTag  = regexp.MustCompile(`(?is)<(h[1-6])\b[^>]*>(.*?)</h[1-6]>`)
	reAnchorTag   = regexp.MustCompile(`(?is)<a\b([^>]*)>(.*?)</a>`)
	reButtonTag   = regexp.MustCompile(`(?is)<button\b([^>]*)>(.*?)</button>`)
	reInputTag    = regexp.MustCompile(`(?is)<(input|select|textarea)\b([^>]*)>`)
	reLabelTag    = regexp.MustCompile(`(?is)<label\b([^>]*)>(.*?)</label>`)
	reAttr        = regexp.MustCompile(`(?i)([a-zA-Z_:][-a-zA-Z0-9_:.]*)\s*(?:=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'=<>` + "`" + `]+)))?`)
	reAnyTag      = regexp.MustCompile(`(?s)<[^>]+>`)
	reWhitespace  = regexp.MustCompile(`\s+`)

	reCSSComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	reCSSVar     = regexp.MustCompile(`(--[a-zA-Z0-9_-]+)\s*:\s*([^;{}]+)`)
	reCSSHex     = regexp.MustCompile(`(?i)#([0-9a-f]{3}|[0-9a-f]{4}|[0-9a-f]{6}|[0-9a-f]{8})\b`)
	reCSSRGB     = regexp.MustCompile(`(?i)rgba?\(\s*\d+\s*,\s*\d+\s*,\s*\d+(?:\s*,\s*[\d.]+)?\s*\)`)
	reCSSFont    = regexp.MustCompile(`(?i)font-family\s*:\s*([^;{}]+)`)
)

func stripComments(s string) string {
	return reHTMLComment.ReplaceAllString(s, " ")
}

func extractAttrs(raw string) map[string]string {
	out := make(map[string]string)
	for _, m := range reAttr.FindAllStringSubmatch(raw, -1) {
		key := strings.ToLower(m[1])
		val := ""
		switch {
		case m[2] != "":
			val = m[2]
		case m[3] != "":
			val = m[3]
		case m[4] != "":
			val = m[4]
		}
		out[key] = html.UnescapeString(strings.TrimSpace(val))
	}
	return out
}

func hasBoolAttr(raw, name string) bool {
	name = strings.ToLower(name)
	for _, m := range reAttr.FindAllStringSubmatch(raw, -1) {
		if strings.ToLower(m[1]) == name {
			return true
		}
	}
	return false
}

func cleanHTMLText(fragment string) string {
	noTags := reAnyTag.ReplaceAllString(fragment, " ")
	unescaped := html.UnescapeString(noTags)
	return strings.TrimSpace(reWhitespace.ReplaceAllString(unescaped, " "))
}

func truncateRunes(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:max]))
}

func extractInlineStyles(htmlSrc string) []string {
	matches := reStyleBlock.FindAllStringSubmatch(htmlSrc, -1)
	if len(matches) == 0 {
		return nil
	}
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if body := strings.TrimSpace(m[1]); body != "" {
			out = append(out, body)
		}
	}
	return out
}

func extractTitleAndH1(htmlSrc string) (title, h1 string) {
	cleaned := stripComments(htmlSrc)
	if m := reTitleTag.FindStringSubmatch(cleaned); len(m) >= 2 {
		title = cleanHTMLText(m[1])
	}
	for _, m := range reHeadingTag.FindAllStringSubmatch(cleaned, -1) {
		if strings.EqualFold(m[1], "h1") {
			if txt := cleanHTMLText(m[2]); txt != "" {
				h1 = txt
				break
			}
		}
	}
	return title, h1
}

func extractMarkdownTitle(md string) string {
	for _, line := range strings.Split(md, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(t, "# "))
		}
	}
	return ""
}

func parsePageStructure(htmlSrc string) (title string, headings []Heading, links []LinkItem, forms []FormField, buttons []string, textSummary string) {
	cleaned := stripComments(htmlSrc)
	if m := reTitleTag.FindStringSubmatch(cleaned); len(m) >= 2 {
		title = cleanHTMLText(m[1])
	}

	// Remove script and style blocks for visible structure/text extraction.
	visible := reScriptBlock.ReplaceAllString(cleaned, " ")
	visible = reStyleBlock.ReplaceAllString(visible, " ")

	for _, m := range reHeadingTag.FindAllStringSubmatch(visible, -1) {
		tag := strings.ToLower(m[1])
		lvl := int(tag[1] - '0')
		if txt := cleanHTMLText(m[2]); txt != "" {
			headings = append(headings, Heading{Level: lvl, Text: txt})
		}
	}

	seenLinks := make(map[string]struct{})
	for _, m := range reAnchorTag.FindAllStringSubmatch(visible, -1) {
		attrs := extractAttrs(m[1])
		href := strings.TrimSpace(attrs["href"])
		text := cleanHTMLText(m[2])
		if href == "" && text == "" {
			continue
		}
		key := href + "\x00" + text
		if _, ok := seenLinks[key]; ok {
			continue
		}
		seenLinks[key] = struct{}{}
		links = append(links, LinkItem{Text: text, Href: href})
	}

	labelByFor := make(map[string]string)
	for _, m := range reLabelTag.FindAllStringSubmatch(visible, -1) {
		attrs := extractAttrs(m[1])
		if id := attrs["for"]; id != "" {
			if txt := cleanHTMLText(m[2]); txt != "" {
				labelByFor[id] = txt
			}
		}
	}

	for _, m := range reInputTag.FindAllStringSubmatch(visible, -1) {
		tag := strings.ToLower(m[1])
		attrs := extractAttrs(m[2])
		fieldType := strings.ToLower(attrs["type"])
		if tag == "input" && (fieldType == "hidden") {
			continue
		}
		label := attrs["aria-label"]
		if label == "" && attrs["id"] != "" {
			label = labelByFor[attrs["id"]]
		}
		if tag == "input" && (fieldType == "submit" || fieldType == "button" || fieldType == "reset") {
			btnText := attrs["value"]
			if btnText == "" {
				btnText = label
			}
			if btnText != "" {
				buttons = append(buttons, btnText)
			}
			continue
		}
		forms = append(forms, FormField{
			Tag:         tag,
			Type:        fieldType,
			Name:        attrs["name"],
			Label:       label,
			Placeholder: attrs["placeholder"],
			Required:    hasBoolAttr(m[2], "required"),
		})
	}

	seenButtons := make(map[string]struct{}, len(buttons))
	dedupButtons := make([]string, 0, len(buttons))
	for _, b := range buttons {
		if _, ok := seenButtons[b]; !ok {
			seenButtons[b] = struct{}{}
			dedupButtons = append(dedupButtons, b)
		}
	}
	for _, m := range reButtonTag.FindAllStringSubmatch(visible, -1) {
		txt := cleanHTMLText(m[2])
		if txt == "" {
			attrs := extractAttrs(m[1])
			txt = attrs["aria-label"]
		}
		if txt == "" {
			continue
		}
		if _, ok := seenButtons[txt]; !ok {
			seenButtons[txt] = struct{}{}
			dedupButtons = append(dedupButtons, txt)
		}
	}
	buttons = dedupButtons

	textSummary = truncateRunes(cleanHTMLText(visible), maxTextSummaryRune)
	return title, headings, links, forms, buttons, textSummary
}

func extractDesignTokens(cssChunks [][]byte) DesignTokens {
	var tokens DesignTokens
	varMap := make(map[string]string)
	varOrder := make([]string, 0)
	colorCount := make(map[string]int)
	fontCount := make(map[string]int)

	totalRead := 0
	for _, chunk := range cssChunks {
		if len(chunk) == 0 {
			continue
		}
		remaining := maxTotalCSSBytes - totalRead
		if remaining <= 0 {
			tokens.Truncated = true
			break
		}
		data := chunk
		if len(data) > remaining {
			data = data[:remaining]
			tokens.Truncated = true
		}
		totalRead += len(data)

		css := reCSSComment.ReplaceAllString(string(data), " ")

		for _, m := range reCSSVar.FindAllStringSubmatch(css, -1) {
			name := strings.TrimSpace(m[1])
			val := strings.TrimSpace(m[2])
			if name == "" || val == "" || len(val) > 120 {
				continue
			}
			if _, exists := varMap[name]; !exists {
				if len(varOrder) >= maxDesignVars {
					continue
				}
				varOrder = append(varOrder, name)
			}
			varMap[name] = val
		}

		for _, m := range reCSSHex.FindAllString(css, -1) {
			c := strings.ToLower(m)
			colorCount[c]++
		}
		for _, m := range reCSSRGB.FindAllString(css, -1) {
			c := strings.ToLower(reWhitespace.ReplaceAllString(m, ""))
			colorCount[c]++
		}
		for _, m := range reCSSFont.FindAllStringSubmatch(css, -1) {
			f := strings.TrimSpace(m[1])
			if f == "" || len(f) > 160 {
				continue
			}
			fontCount[f]++
		}
	}

	sort.Strings(varOrder)
	for _, name := range varOrder {
		tokens.Variables = append(tokens.Variables, CSSVar{Name: name, Value: varMap[name]})
	}

	tokens.Colors = topKeysByCount(colorCount, maxDesignColors)
	tokens.Fonts = topKeysByCount(fontCount, maxDesignFonts)
	return tokens
}

func topKeysByCount(counts map[string]int, limit int) []string {
	if len(counts) == 0 {
		return nil
	}
	type kv struct {
		key   string
		count int
	}
	items := make([]kv, 0, len(counts))
	for k, v := range counts {
		items = append(items, kv{k, v})
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].count != items[j].count {
			return items[i].count > items[j].count
		}
		return items[i].key < items[j].key
	})
	if len(items) > limit {
		items = items[:limit]
	}
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.key
	}
	return out
}
