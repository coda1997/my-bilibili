package check

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"gopkg.in/yaml.v3"
)

const contextBudget = 4571

func contextBytes(paths workflowPaths, docs map[string]markdownDocument, skills map[string]string) (int, error) {
	size := len(docs["AGENTS.md"].source) + len(docs[".github/copilot-instructions.md"].source)
	// Match the SessionStart excerpt, not the rest of the status guide.
	for line := range bytes.Lines(docs["STATUS.md"].source) {
		if bytes.HasPrefix(line, []byte("## ")) {
			break
		}
		size += len(line)
	}
	for _, file := range skills {
		name, description, err := skillFrontmatter(docs[file].source)
		if err != nil {
			return 0, fmt.Errorf("%s: %w", file, err)
		}
		size += len(name) + len(description)
	}
	for _, file := range []string{"CLAUDE.md", ".claude/CLAUDE.md", "AGENTS.override.md", "GEMINI.md"} {
		if _, err := paths.root.Lstat(file); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return 0, err
		}
		if file == "CLAUDE.md" || file == "AGENTS.override.md" {
			return 0, fmt.Errorf("%s may mask AGENTS.md; use scoped rules instead", file)
		}
		data, err := paths.readFile(file)
		if err != nil {
			return 0, err
		}
		size += len(data)
	}
	for _, dir := range []string{".claude/rules", ".github/instructions", ".github/skills"} {
		if _, err := paths.root.Lstat(dir); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return 0, err
		}
		err := fs.WalkDir(paths.root.FS(), dir, func(file string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.Type()&fs.ModeSymlink != 0 {
				return fmt.Errorf("%s: symlink cannot be counted in the context budget", file)
			}
			if entry.IsDir() || !strings.HasSuffix(file, ".md") {
				return nil
			}
			if dir == ".github/skills" {
				if entry.Name() == "SKILL.md" {
					return fmt.Errorf("%s: use .agents/skills so routing and the context budget cover this skill", file)
				}
				return nil
			}
			if dir == ".github/instructions" && !strings.HasSuffix(file, ".instructions.md") {
				return nil
			}
			data, err := paths.readFile(file)
			if err != nil {
				return err
			}
			scoped, err := scopedRule(data, dir == ".claude/rules")
			if err != nil {
				return fmt.Errorf("%s: %w", file, err)
			}
			if !scoped {
				size += len(data)
			}
			return nil
		})
		if err != nil {
			return 0, err
		}
	}
	return size, nil
}

func scopedRule(data []byte, claude bool) (bool, error) {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	body, ok := strings.CutPrefix(text, "---\n")
	if !ok {
		return false, nil
	}
	header, _, ok := strings.Cut(body+"\n", "\n---\n")
	if !ok {
		return false, errors.New("unterminated rule frontmatter")
	}
	var meta struct {
		Paths   []string `yaml:"paths"`
		ApplyTo string   `yaml:"applyTo"`
	}
	if err := yaml.Unmarshal([]byte(header), &meta); err != nil {
		return false, err
	}
	patterns := meta.Paths
	if !claude {
		patterns = strings.Split(meta.ApplyTo, ",")
	}
	for _, pattern := range patterns {
		pattern = path.Clean(strings.TrimSpace(pattern))
		for strings.HasPrefix(pattern, "**/") {
			pattern = strings.TrimPrefix(pattern, "**/")
		}
		switch pattern {
		case ".", "*", "**":
			return false, nil
		}
	}
	return len(patterns) > 0, nil
}
