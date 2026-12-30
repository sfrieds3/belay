package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sfrieds3/belay/internal/manifest"
	"github.com/sfrieds3/belay/internal/plan"
	"github.com/sfrieds3/belay/internal/render"
)

// loadVars reads the repo defaults and local overrides for a run.
func loadVars(roots []string, localConfig string, noLocal bool) (map[string]map[string]any, render.Secrets, error) {
	return render.LoadSecrets(varsDirs(roots, localConfig, noLocal)...)
}

// varsDirs returns the template variable directories: every repo's committed
// defaults in run order, then the machine's overrides beside the local config.
func varsDirs(roots []string, localConfig string, noLocal bool) []string {
	dirs := make([]string, 0, len(roots)+1)
	for _, root := range roots {
		dirs = append(dirs, filepath.Join(root, ".belay", "vars"))
	}
	if !noLocal {
		dirs = append(dirs, filepath.Join(filepath.Dir(localConfigPath(localConfig)), "vars"))
	}
	return dirs
}

// jsonTemplate is one rendered template in --json output.
type jsonTemplate struct {
	Target    string `json:"target"`
	Source    string `json:"source"`
	Generated string `json:"generated"`
	Package   string `json:"package"`
	Content   string `json:"content"`
}

// cmdRender prints the rendered templates named by args: a target path
// (~/... or absolute) or a package name. It writes nothing.
func cmdRender(stdout io.Writer, opts plan.Options, home string, args []string, diff, asJSON bool, red *plan.Redactor) error {
	if len(args) == 0 {
		return fmt.Errorf("render requires a target or package name")
	}
	all, err := plan.Templates(opts, func(t plan.Template) bool {
		for _, arg := range args {
			if matchTemplateArg(arg, t, home) {
				return true
			}
		}
		return false
	})
	if err != nil {
		return err
	}
	selected, err := selectTemplates(all, args, home)
	if err != nil {
		return err
	}
	if asJSON {
		report := make([]jsonTemplate, 0, len(selected))
		for _, t := range selected {
			report = append(report, jsonTemplate{Target: t.Target, Source: t.Source, Generated: t.Generated, Package: t.Package, Content: string(t.Content)})
		}
		return json.NewEncoder(stdout).Encode(report)
	}
	header := len(selected) > 1
	for _, t := range selected {
		if header {
			fmt.Fprintf(stdout, "==> %s <==\n", plan.Abbrev(t.Target, home))
		}
		if diff {
			// A real file at the target, such as one an editor saved over the
			// link, is what the user has; otherwise compare the generated file.
			current := t.Generated
			if info, err := os.Lstat(t.Target); err == nil && info.Mode().IsRegular() {
				current = t.Target
			}
			old, err := os.ReadFile(current)
			if err != nil && !os.IsNotExist(err) {
				return err
			}
			fmt.Fprint(stdout, lineDiff(plan.Abbrev(current, home), string(old), string(t.Content), func(line string) string {
				return red.Line(t.Target, line)
			}))
			continue
		}
		if _, err := stdout.Write(t.Content); err != nil {
			return err
		}
	}
	return nil
}

// matchTemplateArg reports whether an argument names a template: a ~/... or
// absolute path is a target, anything else is a package name.
func matchTemplateArg(arg string, t plan.Template, home string) bool {
	if strings.HasPrefix(arg, "~") || filepath.IsAbs(arg) {
		return filepath.Clean(manifest.ExpandHome(arg, home)) == t.Target
	}
	return t.Package == arg
}

// selectTemplates resolves each argument: a ~/... or absolute path is a target,
// anything else is a package name that expands to all of its templates.
func selectTemplates(all map[string]plan.Template, args []string, home string) ([]plan.Template, error) {
	var out []plan.Template
	seen := map[string]bool{}
	for _, arg := range args {
		if strings.HasPrefix(arg, "~") || filepath.IsAbs(arg) {
			target := filepath.Clean(manifest.ExpandHome(arg, home))
			t, ok := all[target]
			if !ok {
				return nil, fmt.Errorf("no template deploys to %s", plan.Abbrev(target, home))
			}
			if !seen[target] {
				out, seen[target] = append(out, t), true
			}
			continue
		}
		var found []plan.Template
		for _, t := range all {
			if matchTemplateArg(arg, t, home) {
				found = append(found, t)
			}
		}
		if len(found) == 0 {
			return nil, fmt.Errorf("package %q has no templates", arg)
		}
		sort.Slice(found, func(i, j int) bool { return found[i].Target < found[j].Target })
		for _, t := range found {
			if !seen[t.Target] {
				out, seen[t.Target] = append(out, t), true
			}
		}
	}
	return out, nil
}

// cmdVars lists the merged variable sets. Values are redacted unless show is
// set, since these files hold secrets.
func cmdVars(stdout io.Writer, vars map[string]map[string]any, show, asJSON bool) error {
	names := make([]string, 0, len(vars))
	for name := range vars {
		names = append(names, name)
	}
	sort.Strings(names)
	if asJSON {
		report := make(map[string]map[string]any, len(vars))
		for _, name := range names {
			keys := sortedKeys(vars[name])
			set := make(map[string]any, len(keys))
			for _, key := range keys {
				set[key] = redact(vars[name][key], show)
			}
			report[name] = set
		}
		return json.NewEncoder(stdout).Encode(report)
	}
	for _, name := range names {
		keys := sortedKeys(vars[name])
		if !show {
			fmt.Fprintf(stdout, "%s: %s\n", name, strings.Join(keys, ", "))
			continue
		}
		values := make([]string, len(keys))
		for i, key := range keys {
			values[i] = fmt.Sprintf("%s=%v", key, vars[name][key])
		}
		fmt.Fprintf(stdout, "%s: %s\n", name, strings.Join(values, ", "))
	}
	return nil
}

func redact(value any, show bool) any {
	if show {
		return value
	}
	return "<redacted>"
}

func sortedKeys(set map[string]any) []string {
	keys := make([]string, 0, len(set))
	for key := range set {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
