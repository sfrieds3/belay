package main

import (
	"fmt"
	"io"
	"os"
	osexec "os/exec"

	"github.com/sfrieds3/belay/internal/plan"
)

// packageKey identifies a package in one repo of the run.
type packageKey struct {
	repo int
	name string
}

// runHooks runs the configured hooks for the plan. Post hooks run for a
// package whose deployment changed; always hooks run for every selected
// package. It returns the failures; one failure never stops the other hooks.
func runHooks(stdout, stderr io.Writer, runs []repoRun, p *plan.Plan, home string) []error {
	changed := changedPackages(p)
	var errs []error
	for _, pkg := range p.Selected {
		if pkg.Repo < 0 || pkg.Repo >= len(runs) || runs[pkg.Repo].Config == nil {
			continue
		}
		run := runs[pkg.Repo]
		hook, ok := run.Config.Hooks[pkg.Name]
		if !ok {
			continue
		}
		var commands []string
		if changed[packageKey{repo: pkg.Repo, name: pkg.Name}] {
			commands = append(commands, hook.Post...)
		}
		commands = append(commands, hook.Always...)
		for _, command := range commands {
			if err := runHook(stdout, stderr, run.Root, pkg, home, command); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errs
}

// runHook runs one hook command in the repo root with the package in the
// environment.
func runHook(stdout, stderr io.Writer, repo string, pkg plan.Package, home, command string) error {
	cmd := osexec.Command("sh", "-c", command)
	cmd.Dir = repo
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.Env = append(os.Environ(),
		"BELAY_REPO="+repo,
		"BELAY_PACKAGE="+pkg.Name,
		"BELAY_HOME="+home,
	)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("hook %s in %s: %s: %w", pkg.Name, repo, command, err)
	}
	return nil
}

// changedPackages returns the packages whose deployment the plan changes.
func changedPackages(p *plan.Plan) map[packageKey]bool {
	changed := map[packageKey]bool{}
	for _, a := range p.Actions {
		if a.Changed() && a.Package != "" {
			changed[packageKey{repo: a.Repo, name: a.Package}] = true
		}
	}
	return changed
}
