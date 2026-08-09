package harness

import (
	"regexp"
	"strings"
)

// PromptTemplateDiagnosticCode is a prompt template diagnostic code.
type PromptTemplateDiagnosticCode string

const (
	PromptTemplateDiagnosticFileInfoFailed PromptTemplateDiagnosticCode = "file_info_failed"
	PromptTemplateDiagnosticListFailed     PromptTemplateDiagnosticCode = "list_failed"
	PromptTemplateDiagnosticReadFailed     PromptTemplateDiagnosticCode = "read_failed"
	PromptTemplateDiagnosticParseFailed    PromptTemplateDiagnosticCode = "parse_failed"
)

// PromptTemplateDiagnostic is a warning produced while loading prompt templates.
type PromptTemplateDiagnostic struct {
	Type    string
	Code    PromptTemplateDiagnosticCode
	Message string
	Path    string
}

// LoadPromptTemplates loads prompt templates from one or more paths.
func LoadPromptTemplates(env ExecutionEnv, paths []string) ([]PromptTemplate, []PromptTemplateDiagnostic) {
	var promptTemplates []PromptTemplate
	var diagnostics []PromptTemplateDiagnostic
	for _, path := range paths {
		info := env.FileInfo(path, nil)
		if info.IsErr() {
			if info.Error().Code != FileErrorNotFound {
				diagnostics = append(diagnostics, PromptTemplateDiagnostic{Type: "warning", Code: PromptTemplateDiagnosticFileInfoFailed, Message: info.Error().Message, Path: path})
			}
			continue
		}
		if info.Value().Kind == FileKindDirectory {
			result := loadTemplatesFromDir(env, info.Value().Path)
			promptTemplates = append(promptTemplates, result.promptTemplates...)
			diagnostics = append(diagnostics, result.diagnostics...)
		} else if info.Value().Kind == FileKindFile && strings.HasSuffix(info.Value().Name, ".md") {
			result := loadTemplateFromFile(env, info.Value().Path, info.Value().Name)
			if result.promptTemplate != nil {
				promptTemplates = append(promptTemplates, *result.promptTemplate)
			}
			diagnostics = append(diagnostics, result.diagnostics...)
		}
	}
	return promptTemplates, diagnostics
}

type templateLoadResult struct {
	promptTemplates []PromptTemplate
	diagnostics     []PromptTemplateDiagnostic
}

func loadTemplatesFromDir(env ExecutionEnv, dir string) templateLoadResult {
	var promptTemplates []PromptTemplate
	var diagnostics []PromptTemplateDiagnostic
	entries := env.ListDir(dir, nil)
	if entries.IsErr() {
		diagnostics = append(diagnostics, PromptTemplateDiagnostic{Type: "warning", Code: PromptTemplateDiagnosticListFailed, Message: entries.Error().Message, Path: dir})
		return templateLoadResult{promptTemplates, diagnostics}
	}
	sorted := append([]FileInfo{}, entries.Value()...)
	for i := 1; i < len(sorted); i++ {
		for j := i; j > 0 && sorted[j].Name < sorted[j-1].Name; j-- {
			sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
		}
	}
	for _, entry := range sorted {
		if entry.Kind != FileKindFile || !strings.HasSuffix(entry.Name, ".md") {
			continue
		}
		result := loadTemplateFromFile(env, entry.Path, entry.Name)
		if result.promptTemplate != nil {
			promptTemplates = append(promptTemplates, *result.promptTemplate)
		}
		diagnostics = append(diagnostics, result.diagnostics...)
	}
	return templateLoadResult{promptTemplates, diagnostics}
}

type templateFileResult struct {
	promptTemplate *PromptTemplate
	diagnostics    []PromptTemplateDiagnostic
}

func loadTemplateFromFile(env ExecutionEnv, filePath, fileName string) templateFileResult {
	var diagnostics []PromptTemplateDiagnostic
	rawContent := env.ReadTextFile(filePath, nil)
	if rawContent.IsErr() {
		diagnostics = append(diagnostics, PromptTemplateDiagnostic{Type: "warning", Code: PromptTemplateDiagnosticReadFailed, Message: rawContent.Error().Message, Path: filePath})
		return templateFileResult{nil, diagnostics}
	}
	frontmatter, body, err := parseFrontmatter(rawContent.Value())
	if err != nil {
		diagnostics = append(diagnostics, PromptTemplateDiagnostic{Type: "warning", Code: PromptTemplateDiagnosticParseFailed, Message: err.Error(), Path: filePath})
		return templateFileResult{nil, diagnostics}
	}
	description := ""
	if d, ok := frontmatter["description"].(string); ok {
		description = d
	}
	if description == "" {
		for _, line := range strings.Split(body, "\n") {
			if strings.TrimSpace(line) != "" {
				description = line
				if len(description) > 60 {
					description = description[:60] + "..."
				}
				break
			}
		}
	}
	name := strings.TrimSuffix(fileName, ".md")
	return templateFileResult{&PromptTemplate{Name: name, Description: description, Content: body}, diagnostics}
}

// ParseCommandArgs parses an argument string using simple shell-style quotes.
func ParseCommandArgs(argsString string) []string {
	var args []string
	var current strings.Builder
	inQuote := byte(0)
	for i := 0; i < len(argsString); i++ {
		char := argsString[i]
		if inQuote != 0 {
			if char == inQuote {
				inQuote = 0
			} else {
				current.WriteByte(char)
			}
		} else if char == '"' || char == '\'' {
			inQuote = char
		} else if char == ' ' || char == '\t' {
			if current.Len() > 0 {
				args = append(args, current.String())
				current.Reset()
			}
		} else {
			current.WriteByte(char)
		}
	}
	if current.Len() > 0 {
		args = append(args, current.String())
	}
	return args
}

var (
	positionalArgPattern = regexp.MustCompile(`\$(\d+)`)
	sliceArgPattern      = regexp.MustCompile(`\$\{@:(\d+)(?::(\d+))?\}`)
)

// SubstituteArgs substitutes prompt template placeholders with command arguments.
func SubstituteArgs(content string, args []string) string {
	result := content
	// Handle positional args.
	result = regexp.MustCompile(`\$(\d+)`).ReplaceAllStringFunc(result, func(m string) string {
		numStr := m[1:]
		num := 0
		for _, c := range numStr {
			num = num*10 + int(c-'0')
		}
		if num >= 1 && num <= len(args) {
			return args[num-1]
		}
		return ""
	})
	result = sliceArgPattern.ReplaceAllStringFunc(result, func(m string) string {
		sub := sliceArgPattern.FindStringSubmatch(m)
		start := 0
		for _, c := range sub[1] {
			start = start*10 + int(c-'0')
		}
		start--
		if start < 0 {
			start = 0
		}
		if len(sub) > 2 && sub[2] != "" {
			length := 0
			for _, c := range sub[2] {
				length = length*10 + int(c-'0')
			}
			end := start + length
			if end > len(args) {
				end = len(args)
			}
			if start > len(args) {
				start = len(args)
			}
			return strings.Join(args[start:end], " ")
		}
		if start > len(args) {
			start = len(args)
		}
		return strings.Join(args[start:], " ")
	})
	allArgs := strings.Join(args, " ")
	result = strings.ReplaceAll(result, "$ARGUMENTS", allArgs)
	result = strings.ReplaceAll(result, "$@", allArgs)
	return result
}

// FormatPromptTemplateInvocation formats a prompt template invocation.
func FormatPromptTemplateInvocation(template PromptTemplate, args []string) string {
	return SubstituteArgs(template.Content, args)
}
