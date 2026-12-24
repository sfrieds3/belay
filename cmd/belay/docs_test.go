package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/sfrieds3/belay/internal/manifest"
)

var (
	docLink    = regexp.MustCompile(`\]\(([^)\s]+)\)`)
	docHeading = regexp.MustCompile(`(?m)^#+ (.+)$`)
	docFence   = regexp.MustCompile("(?s)```(\\w*)\n(.*?)```")
	docSlug    = regexp.MustCompile(`[^a-z0-9 -]`)
)

// Links between the README and docs resolve, headings included, and every
// config example parses.
func TestDocs(t *testing.T) {
	root := filepath.Join("..", "..")
	pages, err := filepath.Glob(filepath.Join(root, "docs", "*.md"))
	if err != nil || len(pages) == 0 {
		t.Fatalf("no docs: %v", err)
	}
	readme := filepath.Join(root, "README.md")
	pages = append(pages, readme)
	anchors := map[string]map[string]bool{}
	for _, page := range pages {
		anchors[page] = map[string]bool{}
		for _, m := range docHeading.FindAllStringSubmatch(docFence.ReplaceAllString(readFile(t, page), ""), -1) {
			slug := docSlug.ReplaceAllString(strings.ToLower(m[1]), "")
			anchors[page][strings.ReplaceAll(slug, " ", "-")] = true
		}
	}
	for _, page := range pages {
		text := readFile(t, page)
		for _, m := range docLink.FindAllStringSubmatch(text, -1) {
			if strings.Contains(m[1], "://") {
				continue
			}
			path, anchor, _ := strings.Cut(m[1], "#")
			target := page
			if path != "" {
				target = filepath.Join(filepath.Dir(page), path)
			}
			if _, err := os.Stat(target); err != nil {
				t.Errorf("%s: broken link %s", page, m[1])
			} else if anchor != "" && !anchors[target][anchor] {
				t.Errorf("%s: no heading for %s", page, m[1])
			}
		}
		for _, m := range docFence.FindAllStringSubmatch(text, -1) {
			if m[1] != "toml" || strings.HasPrefix(m[2], "email =") {
				continue // the exception is a template variable file
			}
			// An example is for the repo config, the local one, or both.
			_, repoErr := manifest.Parse(m[2])
			_, localErr := manifest.ParseLocal(m[2])
			if repoErr != nil && localErr != nil {
				t.Errorf("%s: example does not parse:\nrepo: %v\nlocal: %v\n%s", page, repoErr, localErr, m[2])
			}
		}
	}
}
