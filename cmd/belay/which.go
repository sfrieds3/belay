package main

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/sfrieds3/belay/internal/plan"
)

// cmdWhich reports what places a path. It changes nothing.
func cmdWhich(w io.Writer, out painter, fail func(string), opts plan.Options, home string, args []string) int {
	if len(args) != 1 {
		fail("which takes exactly one PATH")
		return 2
	}
	path, err := whichPath(args[0], home)
	if err != nil {
		fail(err.Error())
		return 2
	}
	placement, err := plan.Which(opts, path)
	if err != nil {
		fail(err.Error())
		return 2
	}
	if placement == nil {
		fmt.Fprintln(w, out.yellow("unmanaged")+": "+plan.Abbrev(path, home))
		return 1
	}
	fmt.Fprintln(w, formatPlacement(placement, home, out))
	if placement.Foreign {
		return 1
	}
	return 0
}

// whichPath resolves the argument: ~/... against home, anything else against
// the working directory.
func whichPath(arg, home string) (string, error) {
	if arg == "~" {
		return home, nil
	}
	if rest, ok := strings.CutPrefix(arg, "~/"); ok {
		return filepath.Join(home, rest), nil
	}
	return filepath.Abs(arg)
}

func formatPlacement(p *plan.Placement, home string, out painter) string {
	label := out.yellow("foreign")
	if p.Local {
		label = out.green("managed") + " local [links]"
	} else if p.Repo != "" {
		pkg := p.Package
		if pkg == "" {
			pkg = "(unknown package)"
		}
		label = out.green("managed") + " " + plan.Abbrev(p.Repo, home) + " [" + pkg + "]"
	}
	return label + ": " + plan.Abbrev(p.Target, home) + " -> " + plan.Abbrev(p.Source, home)
}
