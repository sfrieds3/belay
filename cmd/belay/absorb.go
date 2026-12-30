package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/sfrieds3/belay/internal/digest"
	"github.com/sfrieds3/belay/internal/plan"
)

// cmdAbsorb writes edits made to rendered files back into their templates. A
// template is written only if it then renders exactly the edited file. It
// returns 1 when check is set and there is something to absorb.
func cmdAbsorb(stdout io.Writer, out painter, fail func(string), opts plan.Options, home string, args []string, check bool) int {
	selected, err := templatesFor(opts, home, args)
	if err != nil {
		fail(err.Error())
		return 2
	}
	code := 0
	for _, t := range selected {
		name := plan.Abbrev(t.Target, home)
		current := currentFile(t)
		edited, err := os.ReadFile(current)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			fail(err.Error())
			return 2
		}
		if bytes.Equal(edited, t.Content) {
			continue
		}
		// Without the render the edit was made against, absorbing would also
		// undo whatever changed in the template or its variables since.
		if err := checkBase(t); err != nil {
			fail(fmt.Sprintf("cannot absorb %s: %v", name, err))
			code = 2
			continue
		}
		old, err := os.ReadFile(t.Source)
		if err != nil {
			fail(err.Error())
			return 2
		}
		text, ok := absorbEdit(string(old), string(t.Content), string(edited))
		if ok {
			got, err := t.Render(text)
			ok = err == nil && bytes.Equal(got, edited)
		}
		if !ok {
			fail(fmt.Sprintf("cannot absorb %s: the change touches templated text; make it in %s by hand", name, plan.Abbrev(t.Source, home)))
			writeDiff(stdout, out, lineDiff(name, string(t.Content), string(edited)))
			code = 2
			continue
		}
		writeDiff(stdout, out, lineDiff(plan.Abbrev(t.Source, home), string(old), text))
		if check {
			code = max(code, 1)
			continue
		}
		// Writing in place keeps the mode, and a symlinked template a symlink.
		if err := os.WriteFile(t.Source, []byte(text), 0o644); err != nil {
			fail(err.Error())
			return 2
		}
		if err := recordAbsorbed(t.Generated, edited); err != nil {
			fail(err.Error())
			return 2
		}
		if current == t.Target && !sameFile(t.Target, t.Generated) {
			fmt.Fprintf(stdout, "%s is not a link to the rendered file; belay --backup moves it aside and links it\n", name)
		}
	}
	return code
}

// recordAbsorbed makes an absorbed edit of the generated file the base for
// the next one, as a deploy would.
func recordAbsorbed(generated string, content []byte) error {
	got, err := os.ReadFile(generated)
	if err != nil || !bytes.Equal(got, content) {
		return err
	}
	info, err := os.Stat(generated)
	if err != nil {
		return err
	}
	if err := digest.Record(generated, content, info.Mode().Perm()); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		return err
	}
	return nil
}

// checkBase reports whether the template still renders what belay last wrote.
func checkBase(t plan.Template) error {
	generated, err := os.ReadFile(t.Generated)
	if os.IsNotExist(err) {
		return errors.New("it has not been rendered yet")
	}
	if err != nil {
		return err
	}
	if !bytes.Equal(generated, t.Content) && !digest.Matches(t.Generated, t.Content) {
		return errors.New("the template or its variables changed since belay rendered it; merge by hand")
	}
	return nil
}

// currentFile is the file holding what the user has for a template. A real
// file at the target, such as one an editor saved over the link, wins over the
// generated copy.
func currentFile(t plan.Template) string {
	if info, err := os.Lstat(t.Target); err == nil && info.Mode().IsRegular() {
		return t.Target
	}
	return t.Generated
}

func sameFile(a, b string) bool {
	ai, errA := os.Stat(a)
	bi, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ai, bi)
}

// absorbEdit applies the line changes from rendered to edited onto the
// template text. It reports false unless every change falls on lines the
// template holds verbatim, with no template lines where it could go either way.
func absorbEdit(text, rendered, edited string) (string, bool) {
	tmpl, base := rawLines(text), rawLines(rendered)

	// at maps a rendered line to the literal template line it came from.
	at := map[int]int{}
	ti, ri := 0, 0
	for _, op := range diffOps(tmpl, base) {
		switch op.kind {
		case ' ':
			if !strings.Contains(op.text, "{{") {
				at[ri] = ti
			}
			ti, ri = ti+1, ri+1
		case '-':
			ti++
		case '+':
			ri++
		}
	}

	var out strings.Builder
	var added []string
	done := 0        // template lines copied or replaced
	from, to := 0, 0 // rendered lines the pending change replaces
	flush := func() bool {
		if from == to && len(added) == 0 {
			return true
		}
		var start, end int
		if from < to {
			first, ok := at[from]
			if !ok {
				return false
			}
			for i := from + 1; i < to; i++ {
				if line, ok := at[i]; !ok || line != first+i-from {
					return false
				}
			}
			start, end = first, first+to-from
		} else {
			// An insertion needs its neighbors to be adjacent in the
			// template, or it could land on either side of a directive.
			if from > 0 {
				line, ok := at[from-1]
				if !ok {
					return false
				}
				start = line + 1
			}
			end = len(tmpl)
			if from < len(base) {
				line, ok := at[from]
				if !ok {
					return false
				}
				end = line
			}
			if start != end {
				return false
			}
		}
		out.WriteString(strings.Join(tmpl[done:start], ""))
		out.WriteString(strings.Join(added, ""))
		done, added = end, nil
		return true
	}
	for _, op := range diffOps(base, rawLines(edited)) {
		switch op.kind {
		case ' ':
			if !flush() {
				return "", false
			}
			from, to = to+1, to+1
		case '-':
			to++
		case '+':
			added = append(added, op.text)
		}
	}
	if !flush() {
		return "", false
	}
	out.WriteString(strings.Join(tmpl[done:], ""))
	return out.String(), true
}

// rawLines splits text into lines that keep their terminators.
func rawLines(text string) []string {
	lines := strings.SplitAfter(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}
