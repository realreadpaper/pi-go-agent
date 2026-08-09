package harness

import (
	"path/filepath"
	"regexp"
	"strings"
)

const (
	maxNameLength        = 64
	maxDescriptionLength = 1024
)

var ignoreFileNames = []string{".gitignore", ".ignore", ".fdignore"}

// SkillDiagnosticCode is a skill diagnostic code.
type SkillDiagnosticCode string

const (
	SkillDiagnosticFileInfoFailed  SkillDiagnosticCode = "file_info_failed"
	SkillDiagnosticListFailed      SkillDiagnosticCode = "list_failed"
	SkillDiagnosticReadFailed      SkillDiagnosticCode = "read_failed"
	SkillDiagnosticParseFailed     SkillDiagnosticCode = "parse_failed"
	SkillDiagnosticInvalidMetadata SkillDiagnosticCode = "invalid_metadata"
)

// SkillDiagnostic is a warning produced while loading skills.
type SkillDiagnostic struct {
	Type    string
	Code    SkillDiagnosticCode
	Message string
	Path    string
}

// FormatSkillInvocation formats a skill invocation prompt.
func FormatSkillInvocation(skill Skill, additionalInstructions string) string {
	skillBlock := "<skill name=\"" + skill.Name + "\" location=\"" + skill.FilePath + "\">\nReferences are relative to " + dirnameEnvPath(skill.FilePath) + ".\n\n" + skill.Content + "\n</skill>"
	if additionalInstructions != "" {
		return skillBlock + "\n\n" + additionalInstructions
	}
	return skillBlock
}

// LoadSkills loads skills from one or more directories.
func LoadSkills(env ExecutionEnv, dirs []string) ([]Skill, []SkillDiagnostic) {
	var skills []Skill
	var diagnostics []SkillDiagnostic
	for _, dir := range dirs {
		rootInfo := env.FileInfo(dir, nil)
		if rootInfo.IsErr() {
			if rootInfo.Error().Code != FileErrorNotFound {
				diagnostics = append(diagnostics, SkillDiagnostic{Type: "warning", Code: SkillDiagnosticFileInfoFailed, Message: rootInfo.Error().Message, Path: dir})
			}
			continue
		}
		if rootInfo.Value().Kind != FileKindDirectory {
			continue
		}
		result := loadSkillsFromDir(env, rootInfo.Value().Path, true, rootInfo.Value().Path)
		skills = append(skills, result.skills...)
		diagnostics = append(diagnostics, result.diagnostics...)
	}
	return skills, diagnostics
}

type skillLoadResult struct {
	skills      []Skill
	diagnostics []SkillDiagnostic
}

func loadSkillsFromDir(env ExecutionEnv, dir string, includeRootFiles bool, rootDir string) skillLoadResult {
	var skills []Skill
	var diagnostics []SkillDiagnostic

	dirInfo := env.FileInfo(dir, nil)
	if dirInfo.IsErr() {
		if dirInfo.Error().Code != FileErrorNotFound {
			diagnostics = append(diagnostics, SkillDiagnostic{Type: "warning", Code: SkillDiagnosticFileInfoFailed, Message: dirInfo.Error().Message, Path: dir})
		}
		return skillLoadResult{skills, diagnostics}
	}
	if dirInfo.Value().Kind != FileKindDirectory {
		return skillLoadResult{skills, diagnostics}
	}

	entries := env.ListDir(dir, nil)
	if entries.IsErr() {
		diagnostics = append(diagnostics, SkillDiagnostic{Type: "warning", Code: SkillDiagnosticListFailed, Message: entries.Error().Message, Path: dir})
		return skillLoadResult{skills, diagnostics}
	}

	// Look for SKILL.md first.
	for _, entry := range entries.Value() {
		if entry.Name != "SKILL.md" {
			continue
		}
		if entry.Kind != FileKindFile {
			continue
		}
		relPath := relativeEnvPath(rootDir, entry.Path)
		if isIgnored(relPath) {
			continue
		}
		result := loadSkillFromFile(env, entry.Path, dirInfo.Value().Name)
		if result.skill != nil {
			skills = append(skills, *result.skill)
		}
		diagnostics = append(diagnostics, result.diagnostics...)
		return skillLoadResult{skills, diagnostics}
	}

	// Sort entries by name.
	sorted := append([]FileInfo{}, entries.Value()...)
	for i := 1; i < len(sorted); i++ {
		for j := i; j > 0 && sorted[j].Name < sorted[j-1].Name; j-- {
			sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
		}
	}

	for _, entry := range sorted {
		if strings.HasPrefix(entry.Name, ".") || entry.Name == "node_modules" {
			continue
		}
		relPath := relativeEnvPath(rootDir, entry.Path)
		if isIgnored(relPath) {
			continue
		}
		if entry.Kind == FileKindDirectory {
			result := loadSkillsFromDir(env, entry.Path, false, rootDir)
			skills = append(skills, result.skills...)
			diagnostics = append(diagnostics, result.diagnostics...)
			continue
		}
		if entry.Kind != FileKindFile || !includeRootFiles || !strings.HasSuffix(entry.Name, ".md") {
			continue
		}
		result := loadSkillFromFile(env, entry.Path, dirInfo.Value().Name)
		if result.skill != nil {
			skills = append(skills, *result.skill)
		}
		diagnostics = append(diagnostics, result.diagnostics...)
	}
	return skillLoadResult{skills, diagnostics}
}

func isIgnored(relPath string) bool {
	// Simple ignore: skip hidden files and node_modules.
	if strings.HasPrefix(filepath.Base(relPath), ".") {
		return true
	}
	return strings.Contains(relPath, "node_modules")
}

type skillFileResult struct {
	skill       *Skill
	diagnostics []SkillDiagnostic
}

func loadSkillFromFile(env ExecutionEnv, filePath, parentDirName string) skillFileResult {
	var diagnostics []SkillDiagnostic
	rawContent := env.ReadTextFile(filePath, nil)
	if rawContent.IsErr() {
		diagnostics = append(diagnostics, SkillDiagnostic{Type: "warning", Code: SkillDiagnosticReadFailed, Message: rawContent.Error().Message, Path: filePath})
		return skillFileResult{nil, diagnostics}
	}

	frontmatter, body, err := parseFrontmatter(rawContent.Value())
	if err != nil {
		diagnostics = append(diagnostics, SkillDiagnostic{Type: "warning", Code: SkillDiagnosticParseFailed, Message: err.Error(), Path: filePath})
		return skillFileResult{nil, diagnostics}
	}

	description := ""
	if d, ok := frontmatter["description"].(string); ok {
		description = d
	}
	for _, e := range validateDescription(description) {
		diagnostics = append(diagnostics, SkillDiagnostic{Type: "warning", Code: SkillDiagnosticInvalidMetadata, Message: e, Path: filePath})
	}

	name := parentDirName
	if n, ok := frontmatter["name"].(string); ok {
		name = n
	}
	for _, e := range validateName(name, parentDirName) {
		diagnostics = append(diagnostics, SkillDiagnostic{Type: "warning", Code: SkillDiagnosticInvalidMetadata, Message: e, Path: filePath})
	}

	if description == "" || strings.TrimSpace(description) == "" {
		return skillFileResult{nil, diagnostics}
	}

	disableModelInvocation := false
	if d, ok := frontmatter["disable-model-invocation"].(bool); ok {
		disableModelInvocation = d
	}

	return skillFileResult{&Skill{
		Name: name, Description: description, Content: body, FilePath: filePath, DisableModelInvocation: disableModelInvocation,
	}, diagnostics}
}

var namePattern = regexp.MustCompile(`^[a-z0-9-]+$`)

func validateName(name, parentDirName string) []string {
	var errors []string
	if name != parentDirName {
		errors = append(errors, "name \""+name+"\" does not match parent directory \""+parentDirName+"\"")
	}
	if len(name) > maxNameLength {
		errors = append(errors, "name exceeds "+itoa(maxNameLength)+" characters ("+itoa(len(name))+")")
	}
	if !namePattern.MatchString(name) {
		errors = append(errors, "name contains invalid characters (must be lowercase a-z, 0-9, hyphens only)")
	}
	if strings.HasPrefix(name, "-") || strings.HasSuffix(name, "-") {
		errors = append(errors, "name must not start or end with a hyphen")
	}
	if strings.Contains(name, "--") {
		errors = append(errors, "name must not contain consecutive hyphens")
	}
	return errors
}

func validateDescription(description string) []string {
	var errors []string
	if description == "" || strings.TrimSpace(description) == "" {
		errors = append(errors, "description is required")
	} else if len(description) > maxDescriptionLength {
		errors = append(errors, "description exceeds "+itoa(maxDescriptionLength)+" characters ("+itoa(len(description))+")")
	}
	return errors
}

func parseFrontmatter(content string) (map[string]any, string, error) {
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	if !strings.HasPrefix(normalized, "---") {
		return map[string]any{}, normalized, nil
	}
	endIndex := strings.Index(normalized, "\n---")
	if endIndex == -1 {
		return map[string]any{}, normalized, nil
	}
	yamlString := normalized[4:endIndex]
	body := strings.TrimSpace(normalized[endIndex+4:])
	frontmatter, err := parseYAML(yamlString)
	if err != nil {
		return nil, "", err
	}
	return frontmatter, body, nil
}

func dirnameEnvPath(path string) string {
	normalized := strings.TrimRight(path, "/\\")
	sep := strings.LastIndexAny(normalized, "/\\")
	if sep <= 0 {
		return "/"
	}
	return normalized[:sep]
}

func relativeEnvPath(root, path string) string {
	normalizedRoot := strings.TrimRight(strings.ReplaceAll(root, "\\", "/"), "/")
	normalizedPath := strings.TrimRight(strings.ReplaceAll(path, "\\", "/"), "/")
	if normalizedPath == normalizedRoot {
		return ""
	}
	if strings.HasPrefix(normalizedPath, normalizedRoot+"/") {
		return normalizedPath[len(normalizedRoot)+1:]
	}
	return strings.TrimLeft(normalizedPath, "/")
}
