package analyzer

import (
	"context"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/devsite/devsite/internal/domain"
)

const (
	maxDiffFiles        = 20
	maxDiffLinesPerFile = 200
	maxDiffFileBytes    = 512 << 10 // 512 KiB
	maxLCSCells         = 400_000   // Bound DP table memory (~3 MB)
)

// DiffVersions compares two versions' file manifests, produces bounded unified line diffs for
// modified text files, and summarizes annotation changes across the two versions.
func DiffVersions(
	ctx context.Context,
	fromVer, toVer domain.Version,
	fromFiles, toFiles []domain.VersionFile,
	readBlob ReadBlobFunc,
	fromComments, toComments []domain.Comment,
) (*VersionDiff, error) {
	fromMap := make(map[string]domain.VersionFile, len(fromFiles))
	for _, f := range fromFiles {
		fromMap[normalizeRelPath(f.RelPath)] = f
	}
	toMap := make(map[string]domain.VersionFile, len(toFiles))
	for _, f := range toFiles {
		toMap[normalizeRelPath(f.RelPath)] = f
	}

	allPaths := make(map[string]struct{}, len(fromMap)+len(toMap))
	for p := range fromMap {
		allPaths[p] = struct{}{}
	}
	for p := range toMap {
		allPaths[p] = struct{}{}
	}
	sortedPaths := make([]string, 0, len(allPaths))
	for p := range allPaths {
		sortedPaths = append(sortedPaths, p)
	}
	sort.Strings(sortedPaths)

	diff := &VersionDiff{
		FromVersionNum: fromVer.VersionNum,
		ToVersionNum:   toVer.VersionNum,
		Files:          make([]FileDiffEntry, 0, len(sortedPaths)),
		Comments:       summarizeCommentDiff(fromComments, toComments),
	}

	diffGenerated := 0
	for _, p := range sortedPaths {
		oldF, inFrom := fromMap[p]
		newF, inTo := toMap[p]

		entry := FileDiffEntry{
			RelPath: p,
			Role:    classifyFileRole(p),
		}

		switch {
		case !inFrom && inTo:
			entry.Status = "added"
			entry.NewSize = newF.SizeBytes
			entry.NewSHA256 = newF.SHA256
			diff.Summary.Added++
		case inFrom && !inTo:
			entry.Status = "removed"
			entry.OldSize = oldF.SizeBytes
			entry.OldSHA256 = oldF.SHA256
			diff.Summary.Removed++
		case oldF.SHA256 == newF.SHA256:
			entry.Status = "unchanged"
			entry.OldSize = oldF.SizeBytes
			entry.NewSize = newF.SizeBytes
			entry.OldSHA256 = oldF.SHA256
			entry.NewSHA256 = newF.SHA256
			diff.Summary.Unchanged++
		default:
			entry.Status = "modified"
			entry.OldSize = oldF.SizeBytes
			entry.NewSize = newF.SizeBytes
			entry.OldSHA256 = oldF.SHA256
			entry.NewSHA256 = newF.SHA256
			diff.Summary.Modified++

			if isDiffableTextFile(p) && readBlob != nil {
				switch {
				case diffGenerated >= maxDiffFiles:
					entry.DiffNote = fmt.Sprintf("diff omitted (max %d files per diff)", maxDiffFiles)
				case oldF.SizeBytes > maxDiffFileBytes || newF.SizeBytes > maxDiffFileBytes:
					entry.DiffNote = "diff omitted (file exceeds 512 KiB)"
				default:
					oldBytes, err1 := readBlob(ctx, oldF.SHA256)
					newBytes, err2 := readBlob(ctx, newF.SHA256)
					if err1 == nil && err2 == nil {
						uDiff, trunc := unifiedLineDiff(p, string(oldBytes), string(newBytes), maxDiffLinesPerFile)
						entry.UnifiedDiff = uDiff
						entry.DiffTrunc = trunc
						diffGenerated++
					} else {
						entry.DiffNote = "diff unavailable (blob read error)"
					}
				}
			}
		}

		diff.Files = append(diff.Files, entry)
	}

	return diff, nil
}

func isDiffableTextFile(rel string) bool {
	switch strings.ToLower(path.Ext(rel)) {
	case ".html", ".htm", ".css", ".js", ".mjs", ".cjs", ".ts", ".md", ".markdown", ".json", ".svg", ".txt", ".xml":
		return true
	default:
		return false
	}
}

func splitLinesNormalized(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// unifiedLineDiff produces a bounded unified diff between oldText and newText.
func unifiedLineDiff(relPath, oldText, newText string, maxLines int) (string, bool) {
	a := splitLinesNormalized(oldText)
	b := splitLinesNormalized(newText)

	// Trim identical prefix and suffix first to minimize LCS matrix.
	prefix := 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(a)-prefix && suffix < len(b)-prefix &&
		a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}

	aMid := a[prefix : len(a)-suffix]
	bMid := b[prefix : len(b)-suffix]

	if len(aMid) == 0 && len(bMid) == 0 {
		return "", false
	}

	lines := []string{
		"--- a/" + relPath,
		"+++ b/" + relPath,
		fmt.Sprintf("@@ -%d,%d +%d,%d @@", prefix+1, len(aMid), prefix+1, len(bMid)),
	}

	// Optional up to 2 context lines before.
	ctxStart := prefix - 2
	if ctxStart < 0 {
		ctxStart = 0
	}
	if ctxStart < prefix {
		lines[2] = fmt.Sprintf("@@ -%d,%d +%d,%d @@", ctxStart+1, len(aMid)+(prefix-ctxStart), ctxStart+1, len(bMid)+(prefix-ctxStart))
		for i := ctxStart; i < prefix; i++ {
			lines = append(lines, " "+a[i])
		}
	}

	var diffBody []string
	if len(aMid)*len(bMid) <= maxLCSCells {
		diffBody = lcsDiff(aMid, bMid)
	} else {
		// Safe fallback for very large edits: show removed then added lines.
		for _, l := range aMid {
			diffBody = append(diffBody, "-"+l)
		}
		for _, l := range bMid {
			diffBody = append(diffBody, "+"+l)
		}
	}

	truncated := false
	for _, l := range diffBody {
		if len(lines) >= maxLines {
			lines = append(lines, fmt.Sprintf("... (truncated at %d lines)", maxLines))
			truncated = true
			break
		}
		lines = append(lines, l)
	}

	if !truncated && suffix > 0 {
		ctxEnd := suffix
		if ctxEnd > 2 {
			ctxEnd = 2
		}
		for i := 0; i < ctxEnd; i++ {
			if len(lines) >= maxLines {
				truncated = true
				break
			}
			lines = append(lines, " "+a[len(a)-suffix+i])
		}
	}

	return strings.Join(lines, "\n"), truncated
}

func lcsDiff(a, b []string) []string {
	m, n := len(a), len(b)
	// dp[i][j] holds LCS length for a[i:] and b[j:]
	dp := make([][]int, m+1)
	for i := range dp {
		dp[i] = make([]int, n+1)
	}
	for i := m - 1; i >= 0; i-- {
		for j := n - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] >= dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}

	out := make([]string, 0, m+n)
	i, j := 0, 0
	for i < m && j < n {
		switch {
		case a[i] == b[j]:
			out = append(out, " "+a[i])
			i++
			j++
		case dp[i+1][j] >= dp[i][j+1]:
			out = append(out, "-"+a[i])
			i++
		default:
			out = append(out, "+"+b[j])
			j++
		}
	}
	for ; i < m; i++ {
		out = append(out, "-"+a[i])
	}
	for ; j < n; j++ {
		out = append(out, "+"+b[j])
	}
	return out
}

func summarizeCommentDiff(fromComments, toComments []domain.Comment) CommentDiffSummary {
	fromByID := make(map[string]domain.Comment, len(fromComments))
	for _, c := range fromComments {
		fromByID[c.ID] = c
	}
	toByID := make(map[string]domain.Comment, len(toComments))
	for _, c := range toComments {
		toByID[c.ID] = c
	}

	var sum CommentDiffSummary
	for _, c := range toComments {
		prev, existed := fromByID[c.ID]
		isSpec := c.Kind == domain.CommentKindSpec
		if !existed {
			if isSpec {
				sum.AddedSpecs++
			} else {
				sum.AddedReviews++
			}
			sum.AddedIDs = append(sum.AddedIDs, c.ID)
			if c.Resolved {
				if isSpec {
					sum.ResolvedSpecs++
				} else {
					sum.ResolvedReviews++
				}
				sum.ResolvedIDs = append(sum.ResolvedIDs, c.ID)
			}
		} else if !prev.Resolved && c.Resolved {
			if isSpec {
				sum.ResolvedSpecs++
			} else {
				sum.ResolvedReviews++
			}
			sum.ResolvedIDs = append(sum.ResolvedIDs, c.ID)
		}
	}
	for _, c := range fromComments {
		if _, exists := toByID[c.ID]; !exists {
			if c.Kind == domain.CommentKindSpec {
				sum.RemovedSpecs++
			} else {
				sum.RemovedReviews++
			}
			sum.RemovedIDs = append(sum.RemovedIDs, c.ID)
		}
	}
	sort.Strings(sum.AddedIDs)
	sort.Strings(sum.ResolvedIDs)
	sort.Strings(sum.RemovedIDs)
	return sum
}
