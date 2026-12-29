package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/sfrieds3/belay/internal/plan"
)

// maxEntries bounds each list in a conflict; the rest are counted.
const maxEntries = 10

// formatBlockage renders the labelled lines under a conflict's target.
func formatBlockage(a plan.Action, home string, p painter) string {
	var b strings.Builder
	row := func(label, text string) {
		if label != "" {
			label += ":"
		}
		// Pad before painting so color codes don't count toward the width.
		fmt.Fprintf(&b, "\n    %s%s", p.dim(fmt.Sprintf("%-8s", label)), text)
	}
	list := func(label string, entries []plan.Entry, line func(rel string, e plan.Entry) string) {
		for i, e := range entries {
			if i == maxEntries {
				row("", fmt.Sprintf("and %d more", len(entries)-i))
				return
			}
			rel, err := filepath.Rel(a.Target, e.Path)
			if err != nil {
				rel = plan.Abbrev(e.Path, home)
			}
			row(label, line(rel, e))
			label = ""
		}
	}
	block := a.Blockage
	switch {
	case a.Source != "" && block.SourceIsDir:
		row("wants", "link to "+plan.Abbrev(a.Source, home)+"/  (directory)")
	case a.Source != "":
		row("wants", "link to "+plan.Abbrev(a.Source, home))
	case len(block.Holds) > 0:
		row("wants", "directory here, to link inside it")
	}
	if block.Found != "" {
		row("found", block.Found)
	}
	if block.Why != "" {
		row("why", block.Why)
	}
	list("clash", block.Clashes, func(rel string, e plan.Entry) string {
		return rel + "  (" + e.Note + ")"
	})
	list("holds", block.Holds, func(rel string, e plan.Entry) string {
		return rel + " -> " + plan.Abbrev(e.Note, home)
	})
	if block.Fix != "" {
		row("fix", block.Fix)
	}
	return b.String()
}
