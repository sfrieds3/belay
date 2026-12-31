package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sfrieds3/belay/internal/plan"
)

// contentTree maps a slash-separated path relative to a target to its file
// contents. The empty key is the target itself when it is a regular file.
type contentTree map[string][]byte

// readContent reads file as the user sees it, following symlinks, into a
// content tree. It reports whether file exists.
func readContent(file string) (contentTree, bool, error) {
	tree := contentTree{}
	exists, err := walkContent(file, "", tree, map[string]bool{})
	return tree, exists, err
}

// walkContent adds the regular files at or below file to tree. stack holds the
// resolved directories on the current path so a link cycle stops descending
// instead of looping.
func walkContent(file, rel string, tree contentTree, stack map[string]bool) (bool, error) {
	info, err := os.Stat(file)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if info.IsDir() {
		real, err := filepath.EvalSymlinks(file)
		if err != nil {
			return false, err
		}
		if stack[real] {
			return true, nil
		}
		stack[real] = true
		defer delete(stack, real)
		entries, err := os.ReadDir(file)
		if err != nil {
			return false, err
		}
		for _, entry := range entries {
			next := path.Join(rel, entry.Name())
			if _, err := walkContent(filepath.Join(file, entry.Name()), next, tree, stack); err != nil {
				return false, err
			}
		}
		return true, nil
	}
	if !info.Mode().IsRegular() {
		// Devices, sockets and the like have no content to diff.
		return true, nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return false, err
	}
	tree[rel] = data
	return true, nil
}

// actionContents returns the current and planned contents of an action's
// target for the actions where a content diff makes sense. ok is false when
// there is nothing to compare, such as a relink whose new source is missing.
func actionContents(a plan.Action) (old, new contentTree, ok bool, err error) {
	switch a.Type {
	case plan.Relink, plan.Replace, plan.Backup:
		if old, _, err = readContent(a.Target); err != nil {
			return nil, nil, false, err
		}
		var exists bool
		if new, exists, err = readContent(a.Source); err != nil {
			return nil, nil, false, err
		}
		return old, new, exists, nil
	case plan.Adopt:
		if old, _, err = readContent(a.Target); err != nil {
			return nil, nil, false, err
		}
		source, exists, err := readContent(a.Source)
		if err != nil {
			return nil, nil, false, err
		}
		if !exists {
			// The target moves in whole, so its content is unchanged.
			return old, old, true, nil
		}
		new = contentTree{}
		for rel, data := range source {
			new[rel] = data
		}
		// Adopting merges the target into the source and the target wins.
		for rel, data := range old {
			new[rel] = data
		}
		return old, new, true, nil
	case plan.Render, plan.Conflict:
		// The only conflict with content to show is edited template output.
		if a.Type == plan.Conflict && !a.Edited {
			break
		}
		if old, _, err = readContent(a.Target); err != nil {
			return nil, nil, false, err
		}
		new = contentTree{}
		for rel, file := range a.Files {
			new[filepath.ToSlash(rel)] = file.Content
		}
		return old, new, true, nil
	}
	return nil, nil, false, nil
}

// treeDiff returns a unified diff for every file that differs between old and
// new, named after target. A file on only one side is shown as an addition or
// a removal.
func treeDiff(target, home string, old, new contentTree, red *plan.Redactor) string {
	seen := make(map[string]bool, len(old)+len(new))
	rels := make([]string, 0, len(old)+len(new))
	for rel := range old {
		if !seen[rel] {
			seen[rel] = true
			rels = append(rels, rel)
		}
	}
	for rel := range new {
		if !seen[rel] {
			seen[rel] = true
			rels = append(rels, rel)
		}
	}
	sort.Strings(rels)

	var out strings.Builder
	for _, rel := range rels {
		before, inOld := old[rel]
		after, inNew := new[rel]
		if inOld && inNew && bytes.Equal(before, after) {
			continue
		}
		file := filepath.Join(target, filepath.FromSlash(rel))
		out.WriteString(lineDiff(plan.Abbrev(file, home), string(before), string(after), func(line string) string {
			return red.Line(file, line)
		}))
	}
	return out.String()
}

// diffHeader labels one action's diff section.
func diffHeader(a plan.Action, home string, out painter) string {
	line := out.yellow(string(a.Type)) + " " + plan.Abbrev(a.Target, home)
	if a.Source != "" && a.Type != plan.Render {
		line += " -> " + plan.Abbrev(a.Source, home)
	}
	if a.Detail != "" {
		line += " " + out.dim("("+a.Detail+")")
	}
	return line
}

// writeEditDiff prints what differs under a conflict over edited generated
// output, and nothing for any other action.
func writeEditDiff(w io.Writer, out painter, a plan.Action, home string, red *plan.Redactor) error {
	if !a.Edited {
		return nil
	}
	old, new, ok, err := actionContents(a)
	if err != nil || !ok {
		return err
	}
	writeDiff(w, out, treeDiff(a.Target, home, old, new, red))
	return nil
}

// writeDiff prints a unified diff, coloring its lines when the painter is on.
func writeDiff(w io.Writer, out painter, diff string) {
	for _, line := range strings.Split(diff, "\n") {
		if line == "" {
			continue
		}
		switch {
		case strings.HasPrefix(line, "@@"):
			line = out.cyan(line)
		case strings.HasPrefix(line, "---"), strings.HasPrefix(line, "+++"):
			line = out.dim(line)
		case strings.HasPrefix(line, "+"):
			line = out.green(line)
		case strings.HasPrefix(line, "-"):
			line = out.red(line)
		}
		fmt.Fprintln(w, line)
	}
}

// cmdDiff prints the plan's content changes as unified diffs. It writes
// nothing.
func cmdDiff(stdout io.Writer, out painter, fail func(string), opts plan.Options, home string, quiet bool, red *plan.Redactor) int {
	p, err := plan.Build(opts)
	if err != nil {
		fail(err.Error())
		return 2
	}
	conflicts := 0
	for _, a := range p.Actions {
		if a.IsConflict() {
			conflicts++
			switch {
			case !quiet:
				fmt.Fprintln(stdout, formatAction(a, home, out))
				if err := writeEditDiff(stdout, out, a, home, red); err != nil {
					fail(err.Error())
					return 2
				}
			case a.RenderFailed:
				fail(a.Detail)
			}
			continue
		}
		old, new, ok, err := actionContents(a)
		if err != nil {
			fail(err.Error())
			return 2
		}
		if ok || a.Type == plan.Backup {
			fmt.Fprintln(stdout, diffHeader(a, home, out))
		}
		if ok {
			writeDiff(stdout, out, treeDiff(a.Target, home, old, new, red))
		}
	}
	if conflicts > 0 {
		return 2
	}
	return 0
}
