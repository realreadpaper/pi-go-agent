package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFormatSkillsForSystemPrompt(t *testing.T) {
	skills := []Skill{
		{Name: "go", Description: "Go development", FilePath: "/skills/go/SKILL.md"},
		{Name: "hidden", Description: "Hidden skill", FilePath: "/skills/hidden/SKILL.md", DisableModelInvocation: true},
	}
	prompt := FormatSkillsForSystemPrompt(skills)
	if !strings.Contains(prompt, "<available_skills>") {
		t.Errorf("expected available_skills block")
	}
	if strings.Contains(prompt, "hidden") {
		t.Errorf("expected hidden skill excluded")
	}
	if !strings.Contains(prompt, "go") {
		t.Errorf("expected go skill included")
	}
}

func TestFormatSkillInvocation(t *testing.T) {
	skill := Skill{Name: "go", Description: "Go", Content: "Use gofmt", FilePath: "/skills/go/SKILL.md"}
	invocation := FormatSkillInvocation(skill, "")
	if !strings.Contains(invocation, "<skill name=\"go\"") {
		t.Errorf("expected skill block")
	}
	if !strings.Contains(invocation, "Use gofmt") {
		t.Errorf("expected skill content")
	}
}

func TestLoadSkills(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "go")
	os.MkdirAll(skillDir, 0o755)
	os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\ndescription: Go development\n---\nUse gofmt\n"), 0o644)

	e := newTestEnv(dir)
	skills, diagnostics := LoadSkills(e, []string{dir})
	if len(skills) != 1 {
		t.Fatalf("expected 1 skill, got %d (diagnostics: %v)", len(skills), diagnostics)
	}
	if skills[0].Name != "go" {
		t.Errorf("expected skill name go, got %q", skills[0].Name)
	}
	if skills[0].Description != "Go development" {
		t.Errorf("expected description, got %q", skills[0].Description)
	}
}

func TestLoadPromptTemplates(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "review.md"), []byte("---\ndescription: Review code\n---\nReview $1\n"), 0o644)

	e := newTestEnv(dir)
	templates, diagnostics := LoadPromptTemplates(e, []string{dir})
	if len(templates) != 1 {
		t.Fatalf("expected 1 template, got %d (diagnostics: %v)", len(templates), diagnostics)
	}
	if templates[0].Name != "review" {
		t.Errorf("expected template name review, got %q", templates[0].Name)
	}
}

func TestSubstituteArgs(t *testing.T) {
	content := "Review $1 and $2. All: $@. Args: $ARGUMENTS. Slice: ${@:1:2}"
	result := SubstituteArgs(content, []string{"a", "b", "c"})
	if !strings.Contains(result, "Review a and b") {
		t.Errorf("expected positional substitution, got %q", result)
	}
	if !strings.Contains(result, "All: a b c") {
		t.Errorf("expected $@ substitution, got %q", result)
	}
	if !strings.Contains(result, "Args: a b c") {
		t.Errorf("expected $ARGUMENTS substitution, got %q", result)
	}
	if !strings.Contains(result, "Slice: a b") {
		t.Errorf("expected slice substitution, got %q", result)
	}
}

func TestParseCommandArgs(t *testing.T) {
	args := ParseCommandArgs(`one "two three" 'four five' six`)
	if len(args) != 4 {
		t.Fatalf("expected 4 args, got %v", args)
	}
	if args[1] != "two three" {
		t.Errorf("expected 'two three', got %q", args[1])
	}
}

func TestTelemetry(t *testing.T) {
	ctx := NewInMemoryTelemetryContext()
	span := StartAiSpan(ctx, "stream", "opencode-go", "deepseek-v4-flash", "openai-completions", true)
	ctx.RecordEvent(span, "chunk", map[string]any{"count": 1})
	ctx.EndSpan(span, map[string]any{"pi.ai.usage.total_tokens": 100}, "ok")

	spans := ctx.Spans()
	if len(spans) != 1 {
		t.Fatalf("expected 1 span, got %d", len(spans))
	}
	if spans[0].Name != "pi.ai.request" {
		t.Errorf("expected span name, got %q", spans[0].Name)
	}
	if len(spans[0].Events) != 1 {
		t.Errorf("expected 1 event, got %d", len(spans[0].Events))
	}
}
