package plan

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sfrieds3/belay/internal/render"
)

// renderActions syncs the generated directory of every selected package that
// has templates. Generated files live in the repo, never in home.
func (p *planner) renderActions() ([]Action, error) {
	byPkg := map[string][]templateEntry{}
	for _, t := range p.l.templates {
		if p.selected[t.owner] {
			byPkg[t.pkg] = append(byPkg[t.pkg], t)
		}
	}
	// A selected package with a generated directory but no templates left
	// still owns that directory: sync it to nothing so stale output goes away.
	for o, dir := range p.l.dirs {
		if !p.selected[o] {
			continue
		}
		if _, ok := byPkg[dir]; ok {
			continue
		}
		if _, err := os.Lstat(filepath.Join(dir, generatedDir)); err == nil {
			byPkg[dir] = nil
		}
	}
	dirs := make([]string, 0, len(byPkg))
	for dir := range byPkg {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	var actions []Action
	for _, pkgDir := range dirs {
		a, err := p.renderAction(pkgDir, byPkg[pkgDir])
		if err != nil {
			return nil, err
		}
		actions = append(actions, a...)
	}
	return actions, nil
}

// renderAction renders one package's templates and compares the result with
// the generated directory on disk. It returns nothing when nothing would
// change, and only conflicts when the directory must be left alone.
func (p *planner) renderAction(pkgDir string, entries []templateEntry) ([]Action, error) {
	genDir := filepath.Join(pkgDir, generatedDir)
	if err := checkGeneratedDir(genDir); err != nil {
		return nil, err
	}
	files := map[string]RenderFile{}
	templates := map[string]templateEntry{}
	refuse := func(target, detail string) Action {
		return Action{Type: Conflict, Target: target, Source: pkgDir, Detail: detail, RenderFailed: true}
	}
	for _, e := range entries {
		content, err := render.RenderFrom(e.source, p.l.data, p.l.fs.readFile)
		if err != nil {
			// One broken template is this package's problem: report it against
			// the generated directory so the rest of the plan still runs, and
			// leave the conflict to make the plan exit 2 as a refusal does.
			return []Action{refuse(genDir, err.Error())}, nil
		}
		info, err := p.l.fs.stat(e.source)
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(genDir, e.generated)
		if err != nil {
			return nil, err
		}
		files[rel] = RenderFile{Content: content, Mode: info.Mode().Perm()}
		templates[rel] = e
	}
	changed, removed, err := diffGenerated(genDir, files)
	if err != nil {
		return nil, err
	}
	missing := false
	if len(files) > 0 {
		if missing, err = IgnoreRuleMissing(genDir); err != nil {
			return []Action{refuse(genDir, err.Error())}, nil
		}
	}
	if changed == 0 && removed == 0 && !missing {
		if unrecorded(genDir, files) {
			p.track = append(p.track, Action{Type: Render, Target: genDir, Source: pkgDir, Files: files})
		}
		return nil, nil
	}
	if changed > 0 || removed > 0 {
		if err := checkUntracked(pkgDir, p.home); err != nil {
			return []Action{refuse(genDir, err.Error())}, nil
		}
		edited, err := editedFiles(genDir, files, p.l.skipFor(pkgDir))
		if err != nil {
			return nil, err
		}
		var conflicts []Action
		for _, rel := range edited {
			path := filepath.Join(genDir, rel)
			short := Abbrev(path, p.home)
			detail := fmt.Sprintf("edited since belay rendered it, and its template is gone (belay diff shows it); delete %s to discard the edit", short)
			want := map[string]RenderFile{}
			if tmpl, ok := templates[rel]; ok {
				want[""] = files[rel]
				detail = fmt.Sprintf("edited since belay rendered it (belay diff shows how); run belay absorb %s, move the change into %s by hand, or delete %s to discard the edit", Abbrev(tmpl.target, p.home), Abbrev(tmpl.source, p.home), short)
			}
			a := refuse(path, detail)
			a.Edited, a.Files = true, want
			conflicts = append(conflicts, a)
		}
		if len(conflicts) > 0 {
			return conflicts, nil
		}
	}
	detail := fmt.Sprintf("%d %s", len(entries), plural(len(entries), "file"))
	if changed > 0 {
		detail += fmt.Sprintf(" (+%d)", changed)
	}
	if removed > 0 {
		detail += fmt.Sprintf(" (-%d)", removed)
	}
	if missing {
		detail += " (+ignore rule)"
	}
	action := Action{Type: Render, Target: genDir, Source: pkgDir, Detail: detail, Files: files}
	for _, pkg := range p.l.pkgs {
		if pkg.Dir == pkgDir {
			action.Package, action.Repo = pkg.Name, pkg.Repo
			break
		}
	}
	return []Action{action}, nil
}

// skipFor returns the skip patterns of the repo that holds pkgDir.
func (l *layout) skipFor(pkgDir string) []string {
	for o, dir := range l.dirs {
		if dir == pkgDir {
			return l.cfgs[o.repo].Skip
		}
	}
	return nil
}

// plural returns one for a count of one and many otherwise.
func plural(n int, many string) string {
	if n == 1 {
		return strings.TrimSuffix(many, "s")
	}
	return many
}

// diffGenerated counts desired files that are missing, differ in content or
// mode, or are not regular files, plus existing files no longer desired.
func diffGenerated(genDir string, files map[string]RenderFile) (changed, removed int, err error) {
	seen := map[string]bool{}
	err = filepath.WalkDir(genDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) && path == genDir {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(genDir, path)
		if err != nil {
			return err
		}
		seen[rel] = true
		want, ok := files[rel]
		if !ok {
			removed++
			return nil
		}
		if !d.Type().IsRegular() {
			changed++
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode().Perm() != want.Mode {
			changed++
			return nil
		}
		got, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !bytes.Equal(got, want.Content) {
			changed++
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	for rel := range files {
		if !seen[rel] {
			changed++
		}
	}
	return changed, removed, nil
}

// Template is one deployed template and its rendered content.
type Template struct {
	Target    string // where it deploys
	Source    string // the .tmpl file
	Generated string // the file the link points at
	Package   string // package name
	Content   []byte
	data      render.Context
}

// Render renders text with the data this template was rendered with.
func (t Template) Render(text string) ([]byte, error) {
	return render.RenderText(t.Source, text, t.data)
}

// Templates renders the templates of the selected packages that keep accepts,
// keyed by target. Rendering only what is asked for lets one broken template
// stay out of the way of an unrelated `belay render`. A nil keep takes all.
// It builds the layout like Build but plans no links and writes nothing.
func Templates(opts Options, keep func(Template) bool) (map[string]Template, error) {
	p, err := newPlanner(opts, false)
	if err != nil {
		return nil, err
	}
	out := map[string]Template{}
	for _, t := range p.l.templates {
		if !p.selected[t.owner] {
			continue
		}
		entry := Template{
			Target:    t.target,
			Source:    t.source,
			Generated: t.generated,
			Package:   t.owner.name,
			data:      p.l.data,
		}
		if keep != nil && !keep(entry) {
			continue
		}
		if entry.Content, err = render.RenderFrom(t.source, p.l.data, p.l.fs.readFile); err != nil {
			return nil, err
		}
		out[t.target] = entry
	}
	return out, nil
}

func checkGeneratedDir(genDir string) error {
	for _, dir := range []string{filepath.Dir(genDir), genDir} {
		info, err := os.Lstat(dir)
		switch {
		case err == nil && (info.Mode()&os.ModeSymlink != 0 || !info.IsDir()):
			return fmt.Errorf("%s: not a directory", dir)
		case err != nil && !os.IsNotExist(err):
			return err
		}
	}
	return nil
}
