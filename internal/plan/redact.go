package plan

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/sfrieds3/belay/internal/render"
)

// redacted replaces a secret in printed diffs.
const redacted = "<redacted>"

// Redactor hides secrets in lines of a diff. A nil Redactor hides nothing.
type Redactor struct {
	opts   Options
	values []string
	files  map[string]*fileSecrets // by target and by generated path
}

// fileSecrets is where one template puts secrets. The file on disk may hold an
// older value, so matching the current values is not enough.
type fileSecrets struct {
	all      bool            // the places can't be told, so hide every line
	prefixes []string        // text before a secret, without spaces
	lines    map[string]bool // lines a template derived from a secret
}

// NewRedactor returns a redactor for the secrets in opts, or nil without any.
// It renders nothing until a line needs it.
func NewRedactor(opts Options) *Redactor {
	if len(opts.Secrets) == 0 {
		return nil
	}
	return &Redactor{opts: opts}
}

// Line returns line, read from or destined for path, with secrets hidden.
func (r *Redactor) Line(path, line string) string {
	if r == nil {
		return line
	}
	if r.files == nil {
		r.load()
	}
	f := r.files[path]
	// Without its template, generated output could hold anything.
	gone := f == nil && strings.Contains(filepath.ToSlash(path), "/"+generatedDir+"/")
	if line == "" {
		return line
	}
	if gone || f != nil && (f.all || f.lines[strings.TrimSpace(line)]) {
		return redacted
	}
	if f != nil {
		for _, prefix := range f.prefixes {
			if cut, ok := after(line, prefix); ok && cut < len(line) {
				line = line[:cut] + redacted
			}
		}
	}
	for _, value := range r.values {
		line = strings.ReplaceAll(line, value, redacted)
	}
	return line
}

// load renders every template twice, with and without the secrets, and notes
// where the two differ.
func (r *Redactor) load() {
	r.files = map[string]*fileSecrets{}
	r.values = r.opts.Secrets.Values(r.opts.Vars)
	// Longest first, so a secret inside another doesn't leave the rest.
	slices.SortFunc(r.values, func(a, b string) int { return cmp.Compare(len(b), len(a)) })
	p, err := newPlanner(r.opts, false)
	if err != nil {
		// No layout means no template is known: generated output stays
		// hidden, and other files still lose the current values.
		return
	}
	masked := p.l.data
	masked.Vars = r.opts.Secrets.Mask(masked.Vars)
	for _, t := range p.l.templates {
		f := &fileSecrets{lines: map[string]bool{}}
		real, err := render.RenderFrom(t.source, p.l.data, p.l.fs.readFile)
		if err == nil {
			var hidden []byte
			if hidden, err = render.RenderFrom(t.source, masked, p.l.fs.readFile); err == nil {
				f.compare(string(real), string(hidden))
			}
		}
		f.all = err != nil
		r.files[t.target], r.files[t.generated] = f, f
	}
}

func (f *fileSecrets) compare(real, hidden string) {
	same := map[string]bool{}
	for _, line := range strings.Split(hidden, "\n") {
		if before, _, ok := strings.Cut(line, render.Placeholder); ok {
			prefix := strings.Join(strings.Fields(before), "")
			if !slices.Contains(f.prefixes, prefix) {
				f.prefixes = append(f.prefixes, prefix)
			}
			continue
		}
		same[line] = true
	}
	for _, line := range strings.Split(real, "\n") {
		if same[line] || strings.TrimSpace(line) == "" {
			continue
		}
		if !slices.ContainsFunc(f.prefixes, func(prefix string) bool { _, ok := after(line, prefix); return ok }) {
			f.lines[strings.TrimSpace(line)] = true
		}
	}
}

// after reports where the text following prefix starts in line, ignoring
// spacing, since tools that edit a file often reformat it.
func after(line, prefix string) (int, bool) {
	rest, cut := prefix, 0
	for i, c := range line {
		if rest == "" {
			break
		}
		if unicode.IsSpace(c) {
			continue
		}
		next, ok := strings.CutPrefix(rest, string(c))
		if !ok {
			return 0, false
		}
		rest, cut = next, i+len(string(c))
	}
	if rest != "" {
		return 0, false
	}
	// Keep the spacing before the secret.
	return len(line) - len(strings.TrimLeftFunc(line[cut:], unicode.IsSpace)), true
}
