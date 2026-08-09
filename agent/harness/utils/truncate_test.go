package utils

import (
	"strings"
	"testing"
)

func TestTruncateHead_NoTruncation(t *testing.T) {
	content := "line1\nline2\nline3"
	res := TruncateHead(content, TruncationOptions{})
	if res.Truncated {
		t.Errorf("expected no truncation")
	}
	if res.Content != content {
		t.Errorf("expected content preserved")
	}
	if res.TotalLines != 3 {
		t.Errorf("expected 3 lines, got %d", res.TotalLines)
	}
}

func TestTruncateHead_LineLimit(t *testing.T) {
	var lines []string
	for i := 0; i < 10; i++ {
		lines = append(lines, "line")
	}
	content := strings.Join(lines, "\n")
	res := TruncateHead(content, TruncationOptions{MaxLines: 3})
	if !res.Truncated {
		t.Errorf("expected truncation")
	}
	if res.TruncatedBy != "lines" {
		t.Errorf("expected truncatedBy=lines, got %q", res.TruncatedBy)
	}
	if res.OutputLines != 3 {
		t.Errorf("expected 3 output lines, got %d", res.OutputLines)
	}
}

func TestTruncateHead_ByteLimit(t *testing.T) {
	content := strings.Repeat("a", 100) + "\n" + strings.Repeat("b", 100)
	res := TruncateHead(content, TruncationOptions{MaxBytes: 50})
	if !res.Truncated {
		t.Errorf("expected truncation")
	}
	if res.TruncatedBy != "bytes" {
		t.Errorf("expected truncatedBy=bytes, got %q", res.TruncatedBy)
	}
}

func TestTruncateHead_FirstLineExceeds(t *testing.T) {
	content := strings.Repeat("a", 100) + "\n" + "b"
	res := TruncateHead(content, TruncationOptions{MaxBytes: 50})
	if !res.FirstLineExceedsLimit {
		t.Errorf("expected firstLineExceedsLimit")
	}
	if res.Content != "" {
		t.Errorf("expected empty content, got %q", res.Content)
	}
}

func TestTruncateTail_NoTruncation(t *testing.T) {
	content := "line1\nline2"
	res := TruncateTail(content, TruncationOptions{})
	if res.Truncated {
		t.Errorf("expected no truncation")
	}
}

func TestTruncateTail_LineLimit(t *testing.T) {
	var lines []string
	for i := 0; i < 10; i++ {
		lines = append(lines, "line")
	}
	content := strings.Join(lines, "\n")
	res := TruncateTail(content, TruncationOptions{MaxLines: 3})
	if !res.Truncated {
		t.Errorf("expected truncation")
	}
	if res.OutputLines != 3 {
		t.Errorf("expected 3 output lines, got %d", res.OutputLines)
	}
	// Tail keeps the LAST lines.
	if !strings.HasSuffix(res.Content, "line") {
		t.Errorf("expected tail content to end with 'line', got %q", res.Content)
	}
}

func TestFormatSize(t *testing.T) {
	if FormatSize(500) != "500B" {
		t.Errorf("expected 500B, got %q", FormatSize(500))
	}
	if FormatSize(2048) != "2.0KB" {
		t.Errorf("expected 2.0KB, got %q", FormatSize(2048))
	}
}

func TestTruncateLine(t *testing.T) {
	text, truncated := TruncateLine("short", 10)
	if truncated {
		t.Errorf("expected no truncation")
	}
	if text != "short" {
		t.Errorf("expected 'short', got %q", text)
	}

	long := strings.Repeat("a", 20)
	text, truncated = TruncateLine(long, 10)
	if !truncated {
		t.Errorf("expected truncation")
	}
	if !strings.Contains(text, "[truncated]") {
		t.Errorf("expected [truncated] suffix, got %q", text)
	}
}
