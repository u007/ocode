package knowledge

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// GenerateIndex regenerates docs/index.md from all conforming docs' frontmatter.
//
// The root index.md frontmatter (containing only okf_version) is preserved.
// Conforming docs are grouped by top-level directory — root-level (no directory)
// docs go under "# Concepts", and each subdirectory gets its own section.
// Within each section, entries are sorted by title, formatted as:
//
//   - [title](path) - description
//
// Non-conforming files (no parseable frontmatter) are listed under
// "# Unclassified" as filename links only (no description).
// Deprecated docs are annotated with "(deprecated)".
//
// On failure, the previous index.md is left intact (write to temp file + rename).
func GenerateIndex(b *Bundle) error {
	docs, err := b.Docs()
	if err != nil {
		return fmt.Errorf("knowledge: generate index: %w", err)
	}

	// Classify docs into conforming and non-conforming.
	type sectionEntry struct {
		path         string
		title        string
		description  string
		isDeprecated bool
	}

	// Map: top-level directory name -> entries
	sections := make(map[string][]sectionEntry)
	var nonConforming []string

	for _, doc := range docs {
		if !doc.Conforming {
			nonConforming = append(nonConforming, doc.Path)
			continue
		}

		dir := topLevelDir(doc.Path)
		entry := sectionEntry{
			path:         doc.Path,
			title:        doc.Title,
			description:  doc.Description,
			isDeprecated: doc.Status == "deprecated",
		}
		sections[dir] = append(sections[dir], entry)
	}

	// Build the index content.
	var buf strings.Builder

	// Preserve okf_version frontmatter from the existing index.md.
	buf.WriteString("---\n")
	buf.WriteString("okf_version: " + b.OKFVersion + "\n")
	buf.WriteString("---\n\n")

	// Sort section names for stable output.
	sectionNames := make([]string, 0, len(sections))
	for name := range sections {
		sectionNames = append(sectionNames, name)
	}
	sort.Strings(sectionNames)

	// Render each section.
	for _, sectionName := range sectionNames {
		entries := sections[sectionName]
		sort.Slice(entries, func(i, j int) bool {
			return strings.ToLower(entries[i].title) < strings.ToLower(entries[j].title)
		})

		heading := sectionName
		if heading == "" {
			heading = "Concepts"
		}
		buf.WriteString("# " + heading + "\n\n")

		for _, entry := range entries {
			path := entry.path
			title := entry.title
			if title == "" {
				title = path
			}
			buf.WriteString("- [" + title + "](" + path + ")")
			if entry.description != "" {
				buf.WriteString(" - " + entry.description)
			}
			if entry.isDeprecated {
				buf.WriteString(" (deprecated)")
			}
			buf.WriteString("\n")
		}
		buf.WriteString("\n")
	}

	// Render non-conforming files under "# Unclassified".
	if len(nonConforming) > 0 {
		sort.Strings(nonConforming)
		buf.WriteString("# Unclassified\n\n")
		for _, path := range nonConforming {
			buf.WriteString("- [" + filepath.Base(path) + "](" + path + ")\n")
		}
		buf.WriteString("\n")
	}

	content := []byte(buf.String())

	// Write to temp file first, then rename atomically.
	indexPath := filepath.Join(b.Root, "index.md")
	tmpFile, err := os.CreateTemp(b.Root, "index.md.tmp.*")
	if err != nil {
		return fmt.Errorf("knowledge: create temp file for index: %w", err)
	}
	tmpPath := tmpFile.Name()

	// Clean up temp file on failure.
	cleanup := true
	defer func() {
		if cleanup {
			os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(content); err != nil {
		tmpFile.Close()
		return fmt.Errorf("knowledge: write temp index: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("knowledge: close temp index: %w", err)
	}

	// Rename atomically (replaces existing index.md if any).
	if err := os.Rename(tmpPath, indexPath); err != nil {
		return fmt.Errorf("knowledge: rename temp index to index.md: %w", err)
	}
	cleanup = false // Success, no cleanup needed.

	return nil
}

// topLevelDir returns the top-level directory name for a bundle-relative path.
// For root-level docs (no directory), returns "".
func topLevelDir(relPath string) string {
	idx := strings.Index(relPath, string(filepath.Separator))
	if idx == -1 {
		// Also check forward slash (bundle-relative paths use /).
		idx = strings.Index(relPath, "/")
	}
	if idx == -1 {
		return ""
	}
	return relPath[:idx]
}
