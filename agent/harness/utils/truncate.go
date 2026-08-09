package utils

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Default truncation limits.
const (
	DefaultMaxLines   = 2000
	DefaultMaxBytes   = 50 * 1024 // 50KB
	GrepMaxLineLength = 500       // Max chars per grep match line
)

// TruncationResult describes the outcome of a truncation.
type TruncationResult struct {
	Content               string
	Truncated             bool
	TruncatedBy           string // "lines", "bytes", or "" if not truncated
	TotalLines            int
	TotalBytes            int
	OutputLines           int
	OutputBytes           int
	LastLinePartial       bool
	FirstLineExceedsLimit bool
	MaxLines              int
	MaxBytes              int
}

// TruncationOptions are options for truncation.
type TruncationOptions struct {
	MaxLines int
	MaxBytes int
}

// FormatSize formats bytes as a human-readable size.
func FormatSize(bytes int) string {
	if bytes < 1024 {
		return itoa(bytes) + "B"
	} else if bytes < 1024*1024 {
		return fmt.Sprintf("%.1fKB", float64(bytes)/1024)
	}
	return fmt.Sprintf("%.1fMB", float64(bytes)/(1024*1024))
}

// TruncateHead truncates content from the head (keep first N lines/bytes).
// Never returns partial lines. If the first line exceeds the byte limit,
// returns empty content with FirstLineExceedsLimit=true.
func TruncateHead(content string, options TruncationOptions) TruncationResult {
	maxLines := options.MaxLines
	if maxLines == 0 {
		maxLines = DefaultMaxLines
	}
	maxBytes := options.MaxBytes
	if maxBytes == 0 {
		maxBytes = DefaultMaxBytes
	}

	totalBytes := utf8ByteLength(content)
	lines := splitLinesForCounting(content)
	totalLines := len(lines)

	if totalLines <= maxLines && totalBytes <= maxBytes {
		return TruncationResult{
			Content: content, Truncated: false, TruncatedBy: "", TotalLines: totalLines, TotalBytes: totalBytes,
			OutputLines: totalLines, OutputBytes: totalBytes, MaxLines: maxLines, MaxBytes: maxBytes,
		}
	}

	firstLineBytes := utf8ByteLength(lines[0])
	if firstLineBytes > maxBytes {
		return TruncationResult{
			Content: "", Truncated: true, TruncatedBy: "bytes", TotalLines: totalLines, TotalBytes: totalBytes,
			OutputLines: 0, OutputBytes: 0, FirstLineExceedsLimit: true, MaxLines: maxLines, MaxBytes: maxBytes,
		}
	}

	var outputLinesArr []string
	outputBytesCount := 0
	truncatedBy := "lines"

	for i := 0; i < len(lines) && i < maxLines; i++ {
		line := lines[i]
		lineBytes := utf8ByteLength(line)
		if i > 0 {
			lineBytes++ // +1 for newline
		}
		if outputBytesCount+lineBytes > maxBytes {
			truncatedBy = "bytes"
			break
		}
		outputLinesArr = append(outputLinesArr, line)
		outputBytesCount += lineBytes
	}

	if len(outputLinesArr) >= maxLines && outputBytesCount <= maxBytes {
		truncatedBy = "lines"
	}

	outputContent := strings.Join(outputLinesArr, "\n")
	finalOutputBytes := utf8ByteLength(outputContent)

	return TruncationResult{
		Content: outputContent, Truncated: true, TruncatedBy: truncatedBy, TotalLines: totalLines, TotalBytes: totalBytes,
		OutputLines: len(outputLinesArr), OutputBytes: finalOutputBytes, MaxLines: maxLines, MaxBytes: maxBytes,
	}
}

// TruncateTail truncates content from the tail (keep last N lines/bytes).
// May return a partial first line if the last line exceeds the byte limit.
func TruncateTail(content string, options TruncationOptions) TruncationResult {
	maxLines := options.MaxLines
	if maxLines == 0 {
		maxLines = DefaultMaxLines
	}
	maxBytes := options.MaxBytes
	if maxBytes == 0 {
		maxBytes = DefaultMaxBytes
	}

	totalBytes := utf8ByteLength(content)
	lines := splitLinesForCounting(content)
	totalLines := len(lines)

	if totalLines <= maxLines && totalBytes <= maxBytes {
		return TruncationResult{
			Content: content, Truncated: false, TruncatedBy: "", TotalLines: totalLines, TotalBytes: totalBytes,
			OutputLines: totalLines, OutputBytes: totalBytes, MaxLines: maxLines, MaxBytes: maxBytes,
		}
	}

	var outputLinesArr []string
	outputBytesCount := 0
	truncatedBy := "lines"
	lastLinePartial := false

	for i := len(lines) - 1; i >= 0 && len(outputLinesArr) < maxLines; i-- {
		line := lines[i]
		lineBytes := utf8ByteLength(line)
		if len(outputLinesArr) > 0 {
			lineBytes++ // +1 for newline
		}
		if outputBytesCount+lineBytes > maxBytes {
			truncatedBy = "bytes"
			if len(outputLinesArr) == 0 {
				truncatedLine := truncateStringToBytesFromEnd(line, maxBytes)
				outputLinesArr = append([]string{truncatedLine}, outputLinesArr...)
				outputBytesCount = utf8ByteLength(truncatedLine)
				lastLinePartial = true
			}
			break
		}
		outputLinesArr = append([]string{line}, outputLinesArr...)
		outputBytesCount += lineBytes
	}

	if len(outputLinesArr) >= maxLines && outputBytesCount <= maxBytes {
		truncatedBy = "lines"
	}

	outputContent := strings.Join(outputLinesArr, "\n")
	finalOutputBytes := utf8ByteLength(outputContent)

	return TruncationResult{
		Content: outputContent, Truncated: true, TruncatedBy: truncatedBy, TotalLines: totalLines, TotalBytes: totalBytes,
		OutputLines: len(outputLinesArr), OutputBytes: finalOutputBytes, LastLinePartial: lastLinePartial,
		MaxLines: maxLines, MaxBytes: maxBytes,
	}
}

// TruncateLine truncates a single line to max characters, adding a [truncated] suffix.
func TruncateLine(line string, maxChars int) (string, bool) {
	if maxChars == 0 {
		maxChars = GrepMaxLineLength
	}
	if len(line) <= maxChars {
		return line, false
	}
	return line[:maxChars] + "... [truncated]", true
}

func utf8ByteLength(content string) int {
	return len(content)
}

func splitLinesForCounting(content string) []string {
	if content == "" {
		return nil
	}
	lines := strings.Split(content, "\n")
	if strings.HasSuffix(content, "\n") {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func truncateStringToBytesFromEnd(str string, maxBytes int) string {
	if maxBytes <= 0 {
		return ""
	}
	// Walk runes from the end, accumulating byte length.
	runes := []rune(str)
	var output []rune
	bytes := 0
	for i := len(runes) - 1; i >= 0; i-- {
		r := runes[i]
		rb := utf8.RuneLen(r)
		if bytes+rb > maxBytes {
			break
		}
		bytes += rb
		output = append([]rune{r}, output...)
	}
	return string(output)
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
