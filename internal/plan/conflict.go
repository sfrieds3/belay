package plan

import (
	"bytes"
	"io/fs"
	"os"
	"sort"
)

// Blockage explains a conflict at a path belay wanted: what is there, what was
// meant to go there, and what to do about it.
type Blockage struct {
	// Found says what occupies the target. It is empty when Why applies instead.
	Found string
	// Why is the reason for a refusal that is not about what occupies the target.
	Why string
	// Fix is what the user can do.
	Fix string
	// SourceIsDir reports whether the action's Source is a directory.
	SourceIsDir bool
	// Clashes are the entries inside a real directory that stop belay from
	// keeping it and linking into it.
	Clashes []Entry
	// Holds are the links that belong inside a directory belay cannot create.
	Holds []Entry
}

// Entry is one path named by a Blockage and a note about it.
type Entry struct {
	Path string
	Note string
}

const fixOccupied = "move it aside, or run belay --backup"

// occupant describes what sits at a link's target.
func (p *planner) occupant(link linkEntry, info fs.FileInfo) *Blockage {
	b := &Blockage{Fix: fixOccupied}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		b.Found = foreignSymlink(link.target)
		b.Fix = "check where it points, then move the symlink aside or run belay --backup"
	case info.IsDir():
		b.Found = "real directory"
	case info.Mode().IsRegular():
		b.Found = "real file"
		if same, ok := p.sameContent(link.target, link.source, info); ok && same {
			b.Found += ", same as the repo's"
		} else if ok {
			b.Found += ", differs from the repo's"
		}
	default:
		b.Found = "special file"
		b.Fix = "move it aside"
	}
	return b
}

func foreignSymlink(path string) string {
	dest, err := ReadLinkDestination(path)
	if err != nil {
		return "symlink not managed by belay"
	}
	return "symlink to " + dest + ", not managed by belay"
}

// sameContent compares a regular file with a link source. ok is false when the
// source is not a readable regular file, such as a template not yet rendered.
func (p *planner) sameContent(target, source string, info fs.FileInfo) (same, ok bool) {
	sourceInfo, err := p.l.fs.stat(source)
	if err != nil || !sourceInfo.Mode().IsRegular() {
		return false, false
	}
	if sourceInfo.Size() != info.Size() {
		return false, true
	}
	want, err := p.l.fs.readFile(source)
	if err != nil {
		return false, false
	}
	got, err := os.ReadFile(target)
	if err != nil {
		return false, false
	}
	return bytes.Equal(got, want), true
}

// explain completes a link conflict with its source.
func (p *planner) explain(a *Action, link linkEntry) {
	a.Source = link.source
	if a.Blockage == nil {
		a.Blockage = &Blockage{Why: a.Detail}
	}
	if info, err := p.l.fs.stat(link.source); err == nil {
		a.Blockage.SourceIsDir = info.IsDir()
	} else {
		a.Blockage.SourceIsDir = link.isDir
	}
	a.Blockage.Clashes = p.clashes(link)
}

// clashes lists the entries below a package directory's target that conflict,
// which is why linkInside could not keep the real directory there. It is best
// effort: an entry that cannot be inspected is left out.
func (p *planner) clashes(link linkEntry) []Entry {
	if !link.isDir || link.config {
		return nil
	}
	if info, err := os.Lstat(link.target); err != nil || !info.IsDir() {
		return nil
	}
	var out []Entry
	for _, target := range p.l.children[link.target] {
		n := p.l.nodes[target]
		child := linkEntry{target: target, source: n.source, isDir: n.isDir, pkg: link.pkg}
		a, err := p.linkAction(child)
		if err != nil || a == nil || !a.IsConflict() {
			continue
		}
		if inner := p.clashes(child); len(inner) > 0 {
			out = append(out, inner...)
			continue
		}
		out = append(out, Entry{Path: target, Note: p.clashNote(child, a)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

func (p *planner) clashNote(link linkEntry, a *Action) string {
	info, err := os.Lstat(link.target)
	if err != nil || a.Blockage == nil {
		return a.Detail
	}
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		return a.Blockage.Found
	case info.IsDir():
		return "real directory here, a file in the repo"
	case link.isDir:
		return "real file here, a directory in the repo"
	}
	if same, ok := p.sameContent(link.target, link.source, info); ok && same {
		return "real file here, same as the repo's"
	} else if ok {
		return "real file here, differs from the repo's"
	}
	return "real file here"
}

// holds lists the selected links that belong below dir.
func (p *planner) holds(dir string) []Entry {
	var out []Entry
	for target, link := range p.planned {
		if target != dir && pathWithin(target, dir) && p.selected[link.pkg] {
			out = append(out, Entry{Path: target, Note: link.source})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}
