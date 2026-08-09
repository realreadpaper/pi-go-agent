package tools

import (
	"fmt"
	"strings"
)

// Edit is a single text replacement.
type Edit struct {
	OldText string
	NewText string
}

type matchedEdit struct {
	editIndex   int
	matchIndex  int
	matchLength int
	newText     string
}

// AppliedEditsResult is the result of applying edits.
type AppliedEditsResult struct {
	BaseContent string
	NewContent  string
}

// DetectLineEnding detects the dominant line ending.
func DetectLineEnding(content string) string {
	crlfIdx := strings.Index(content, "\r\n")
	lfIdx := strings.Index(content, "\n")
	if lfIdx == -1 {
		return "\n"
	}
	if crlfIdx == -1 {
		return "\n"
	}
	if crlfIdx < lfIdx {
		return "\r\n"
	}
	return "\n"
}

// NormalizeToLF normalizes line endings to LF.
func NormalizeToLF(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.ReplaceAll(text, "\r", "\n")
}

// RestoreLineEndings restores the given line ending.
func RestoreLineEndings(text, ending string) string {
	if ending == "\r\n" {
		return strings.ReplaceAll(text, "\n", "\r\n")
	}
	return text
}

// StripBom strips a UTF-8 BOM if present.
func StripBom(content string) (bom, text string) {
	if strings.HasPrefix(content, "\uFEFF") {
		return "\uFEFF", content[1:]
	}
	return "", content
}

// NormalizeForFuzzyMatch normalizes text for fuzzy matching.
func NormalizeForFuzzyMatch(text string) string {
	// Strip trailing whitespace per line.
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " \t")
	}
	text = strings.Join(lines, "\n")
	// Smart quotes to ASCII.
	replacer := strings.NewReplacer(
		"\u2018", "'", "\u2019", "'", "\u201A", "'", "\u201B", "'",
		"\u201C", "\"", "\u201D", "\"", "\u201E", "\"", "\u201F", "\"",
		"\u2010", "-", "\u2011", "-", "\u2012", "-", "\u2013", "-",
		"\u2014", "-", "\u2015", "-", "\u2212", "-",
		"\u00A0", " ", "\u2002", " ", "\u2003", " ", "\u2004", " ",
		"\u2005", " ", "\u2006", " ", "\u2007", " ", "\u2008", " ",
		"\u2009", " ", "\u200A", " ", "\u202F", " ", "\u205F", " ",
		"\u3000", " ",
	)
	return replacer.Replace(text)
}

// FuzzyFindText finds oldText in content, trying exact match first, then fuzzy.
type FuzzyMatchResult struct {
	Found                 bool
	Index                 int
	MatchLength           int
	UsedFuzzyMatch        bool
	ContentForReplacement string
}

// FuzzyFindText finds oldText in content.
func FuzzyFindText(content, oldText string) FuzzyMatchResult {
	exactIndex := strings.Index(content, oldText)
	if exactIndex != -1 {
		return FuzzyMatchResult{Found: true, Index: exactIndex, MatchLength: len(oldText), UsedFuzzyMatch: false, ContentForReplacement: content}
	}

	fuzzyContent := NormalizeForFuzzyMatch(content)
	fuzzyOldText := NormalizeForFuzzyMatch(oldText)
	fuzzyIndex := strings.Index(fuzzyContent, fuzzyOldText)
	if fuzzyIndex == -1 {
		return FuzzyMatchResult{Found: false, Index: -1, MatchLength: 0, UsedFuzzyMatch: false, ContentForReplacement: content}
	}
	return FuzzyMatchResult{Found: true, Index: fuzzyIndex, MatchLength: len(fuzzyOldText), UsedFuzzyMatch: true, ContentForReplacement: fuzzyContent}
}

func countOccurrences(content, oldText string) int {
	fuzzyContent := NormalizeForFuzzyMatch(content)
	fuzzyOldText := NormalizeForFuzzyMatch(oldText)
	return strings.Count(fuzzyContent, fuzzyOldText)
}

// ApplyEditsToNormalizedContent applies one or more exact-text replacements to
// LF-normalized content.
func ApplyEditsToNormalizedContent(normalizedContent string, edits []Edit, path string) (AppliedEditsResult, error) {
	normalizedEdits := make([]Edit, len(edits))
	for i, edit := range edits {
		normalizedEdits[i] = Edit{OldText: NormalizeToLF(edit.OldText), NewText: NormalizeToLF(edit.NewText)}
	}

	for i, edit := range normalizedEdits {
		if len(edit.OldText) == 0 {
			return AppliedEditsResult{}, getEmptyOldTextError(path, i, len(normalizedEdits))
		}
	}

	initialMatches := make([]FuzzyMatchResult, len(normalizedEdits))
	usedFuzzyMatch := false
	for i, edit := range normalizedEdits {
		initialMatches[i] = FuzzyFindText(normalizedContent, edit.OldText)
		if initialMatches[i].UsedFuzzyMatch {
			usedFuzzyMatch = true
		}
	}
	replacementBaseContent := normalizedContent
	if usedFuzzyMatch {
		replacementBaseContent = NormalizeForFuzzyMatch(normalizedContent)
	}

	type matchedEditLocal struct {
		editIndex   int
		matchIndex  int
		matchLength int
		newText     string
	}
	var matchedEdits []matchedEdit
	for i, edit := range normalizedEdits {
		matchResult := FuzzyFindText(replacementBaseContent, edit.OldText)
		if !matchResult.Found {
			return AppliedEditsResult{}, getNotFoundError(path, i, len(normalizedEdits))
		}
		occurrences := countOccurrences(replacementBaseContent, edit.OldText)
		if occurrences > 1 {
			return AppliedEditsResult{}, getDuplicateError(path, i, len(normalizedEdits), occurrences)
		}
		matchedEdits = append(matchedEdits, matchedEdit{editIndex: i, matchIndex: matchResult.Index, matchLength: matchResult.MatchLength, newText: edit.NewText})
	}

	// Sort by match index and check for overlaps.
	for i := 1; i < len(matchedEdits); i++ {
		prev := matchedEdits[i-1]
		cur := matchedEdits[i]
		if prev.matchIndex+prev.matchLength > cur.matchIndex {
			return AppliedEditsResult{}, fmt.Errorf("edits[%d] and edits[%d] overlap in %s. Merge them into one edit or target disjoint regions.", prev.editIndex, cur.editIndex, path)
		}
	}

	baseContent := normalizedContent
	newContent := applyReplacements(replacementBaseContent, matchedEdits)

	if baseContent == newContent {
		return AppliedEditsResult{}, getNoChangeError(path, len(normalizedEdits))
	}
	return AppliedEditsResult{BaseContent: baseContent, NewContent: newContent}, nil
}

func applyReplacements(content string, replacements []matchedEdit) string {
	result := content
	for i := len(replacements) - 1; i >= 0; i-- {
		r := replacements[i]
		result = result[:r.matchIndex] + r.newText + result[r.matchIndex+r.matchLength:]
	}
	return result
}

func getNotFoundError(path string, editIndex, totalEdits int) error {
	if totalEdits == 1 {
		return fmt.Errorf("Could not find the exact text in %s. The old text must match exactly including all whitespace and newlines.", path)
	}
	return fmt.Errorf("Could not find edits[%d] in %s. The oldText must match exactly including all whitespace and newlines.", editIndex, path)
}

func getDuplicateError(path string, editIndex, totalEdits, occurrences int) error {
	if totalEdits == 1 {
		return fmt.Errorf("Found %d occurrences of the text in %s. The text must be unique. Please provide more context to make it unique.", occurrences, path)
	}
	return fmt.Errorf("Found %d occurrences of edits[%d] in %s. Each oldText must be unique. Please provide more context to make it unique.", occurrences, editIndex, path)
}

func getEmptyOldTextError(path string, editIndex, totalEdits int) error {
	if totalEdits == 1 {
		return fmt.Errorf("oldText must not be empty in %s.", path)
	}
	return fmt.Errorf("edits[%d].oldText must not be empty in %s.", editIndex, path)
}

func getNoChangeError(path string, totalEdits int) error {
	if totalEdits == 1 {
		return fmt.Errorf("No changes made to %s. The replacement produced identical content. This might indicate an issue with special characters or the text not existing as expected.", path)
	}
	return fmt.Errorf("No changes made to %s. The replacements produced identical content.", path)
}

// DiffResult is the result of GenerateDiffString.
type DiffResult struct {
	Diff             string
	FirstChangedLine *int
}

// GenerateDiffString generates a display-oriented diff string with line numbers
// and context. Returns both the diff string and the first changed line number.
func GenerateDiffString(oldContent, newContent string, contextLines ...int) DiffResult {
	ctx := 4
	if len(contextLines) > 0 {
		ctx = contextLines[0]
	}
	oldLines := strings.Split(oldContent, "\n")
	newLines := strings.Split(newContent, "\n")
	maxLineNum := len(oldLines)
	if len(newLines) > maxLineNum {
		maxLineNum = len(newLines)
	}
	lineNumWidth := len(itoa(maxLineNum))

	// Compute a simple line diff.
	diff := diffLines(oldContent, newContent)
	var output []string
	oldLineNum := 1
	newLineNum := 1
	var firstChangedLine *int
	lastWasChange := false

	for i, part := range diff {
		raw := strings.Split(part.text, "\n")
		if len(raw) > 0 && raw[len(raw)-1] == "" {
			raw = raw[:len(raw)-1]
		}
		if part.added || part.removed {
			if firstChangedLine == nil {
				fl := newLineNum
				firstChangedLine = &fl
			}
			for _, line := range raw {
				if part.added {
					output = append(output, "+"+padLeft(itoa(newLineNum), lineNumWidth)+" "+line)
					newLineNum++
				} else {
					output = append(output, "-"+padLeft(itoa(oldLineNum), lineNumWidth)+" "+line)
					oldLineNum++
				}
			}
			lastWasChange = true
		} else {
			nextIsChange := i < len(diff)-1 && (diff[i+1].added || diff[i+1].removed)
			hasLeading := lastWasChange
			hasTrailing := nextIsChange
			if hasLeading && hasTrailing {
				if len(raw) <= ctx*2 {
					for _, line := range raw {
						output = append(output, " "+padLeft(itoa(oldLineNum), lineNumWidth)+" "+line)
						oldLineNum++
						newLineNum++
					}
				} else {
					leading := raw[:ctx]
					trailing := raw[len(raw)-ctx:]
					skipped := len(raw) - len(leading) - len(trailing)
					for _, line := range leading {
						output = append(output, " "+padLeft(itoa(oldLineNum), lineNumWidth)+" "+line)
						oldLineNum++
						newLineNum++
					}
					output = append(output, " "+padLeft("", lineNumWidth)+" ...")
					oldLineNum += skipped
					newLineNum += skipped
					for _, line := range trailing {
						output = append(output, " "+padLeft(itoa(oldLineNum), lineNumWidth)+" "+line)
						oldLineNum++
						newLineNum++
					}
				}
			} else if hasLeading {
				shown := raw
				if len(shown) > ctx {
					shown = shown[:ctx]
				}
				skipped := len(raw) - len(shown)
				for _, line := range shown {
					output = append(output, " "+padLeft(itoa(oldLineNum), lineNumWidth)+" "+line)
					oldLineNum++
					newLineNum++
				}
				if skipped > 0 {
					output = append(output, " "+padLeft("", lineNumWidth)+" ...")
					oldLineNum += skipped
					newLineNum += skipped
				}
			} else if hasTrailing {
				skipped := len(raw) - ctx
				if skipped < 0 {
					skipped = 0
				}
				if skipped > 0 {
					output = append(output, " "+padLeft("", lineNumWidth)+" ...")
					oldLineNum += skipped
					newLineNum += skipped
				}
				for _, line := range raw[skipped:] {
					output = append(output, " "+padLeft(itoa(oldLineNum), lineNumWidth)+" "+line)
					oldLineNum++
					newLineNum++
				}
			} else {
				oldLineNum += len(raw)
				newLineNum += len(raw)
			}
			lastWasChange = false
		}
	}
	return DiffResult{Diff: strings.Join(output, "\n"), FirstChangedLine: firstChangedLine}
}

// GenerateUnifiedPatch generates a standard unified patch.
func GenerateUnifiedPatch(path, oldContent, newContent string, contextLines ...int) string {
	_ = contextLines
	diff := diffLines(oldContent, newContent)
	var sb strings.Builder
	sb.WriteString("--- " + path + "\n")
	sb.WriteString("+++ " + path + "\n")
	// Group hunks.
	var hunks [][]diffPart
	var current []diffPart
	for _, part := range diff {
		if part.added || part.removed {
			current = append(current, part)
		} else if len(current) > 0 {
			hunks = append(hunks, current)
			current = nil
		}
	}
	if len(current) > 0 {
		hunks = append(hunks, current)
	}
	oldLine := 1
	newLine := 1
	for _, hunk := range hunks {
		// Compute hunk start.
		startOld := oldLine
		startNew := newLine
		// Count lines in hunk.
		var hunkOld, hunkNew int
		for _, part := range hunk {
			lines := strings.Split(part.text, "\n")
			if len(lines) > 0 && lines[len(lines)-1] == "" {
				lines = lines[:len(lines)-1]
			}
			if part.added {
				hunkNew += len(lines)
			} else if part.removed {
				hunkOld += len(lines)
			}
		}
		sb.WriteString(fmt.Sprintf("@@ -%d,%d +%d,%d @@\n", startOld, hunkOld, startNew, hunkNew))
		for _, part := range hunk {
			lines := strings.Split(part.text, "\n")
			if len(lines) > 0 && lines[len(lines)-1] == "" {
				lines = lines[:len(lines)-1]
			}
			prefix := " "
			if part.added {
				prefix = "+"
			} else if part.removed {
				prefix = "-"
			}
			for _, line := range lines {
				sb.WriteString(prefix + line + "\n")
			}
			if part.added {
				newLine += len(lines)
			} else if part.removed {
				oldLine += len(lines)
			}
		}
	}
	return sb.String()
}

type diffPart struct {
	text    string
	added   bool
	removed bool
}

// diffLines computes a simple line-based diff (LCS-based).
func diffLines(oldContent, newContent string) []diffPart {
	oldLines := splitLinesKeepEnding(oldContent)
	newLines := splitLinesKeepEnding(newContent)
	lcs := lcs(oldLines, newLines)
	var result []diffPart
	i, j := 0, 0
	for _, lcsLine := range lcs {
		for i < len(oldLines) && oldLines[i] != lcsLine {
			result = append(result, diffPart{text: oldLines[i], removed: true})
			i++
		}
		for j < len(newLines) && newLines[j] != lcsLine {
			result = append(result, diffPart{text: newLines[j], added: true})
			j++
		}
		if i < len(oldLines) && j < len(newLines) && oldLines[i] == lcsLine && newLines[j] == lcsLine {
			result = append(result, diffPart{text: lcsLine})
			i++
			j++
		}
	}
	for i < len(oldLines) {
		result = append(result, diffPart{text: oldLines[i], removed: true})
		i++
	}
	for j < len(newLines) {
		result = append(result, diffPart{text: newLines[j], added: true})
		j++
	}
	return result
}

func splitLinesKeepEnding(content string) []string {
	if content == "" {
		return nil
	}
	lines := strings.Split(content, "\n")
	if strings.HasSuffix(content, "\n") {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func lcs(a, b []string) []string {
	n, m := len(a), len(b)
	dp := make([][]int, n+1)
	for i := range dp {
		dp[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else if dp[i+1][j] > dp[i][j+1] {
				dp[i][j] = dp[i+1][j]
			} else {
				dp[i][j] = dp[i][j+1]
			}
		}
	}
	var result []string
	i, j := 0, 0
	for i < n && j < m {
		if a[i] == b[j] {
			result = append(result, a[i])
			i++
			j++
		} else if dp[i+1][j] >= dp[i][j+1] {
			i++
		} else {
			j++
		}
	}
	return result
}

func padLeft(s string, width int) string {
	for len(s) < width {
		s = " " + s
	}
	return s
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
