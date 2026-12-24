package main

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/sfrieds3/belay/internal/manifest"
	"github.com/sfrieds3/belay/internal/plan"
	"github.com/sfrieds3/belay/internal/render"
)

type doctorOptions struct {
	dirs                       []string
	home, localConfig, profile string
	noLocal, noForeign, quiet  bool
}

func runDoctor(args []string, stdout io.Writer, out painter, fail func(string), warn func(*manifest.Config), opts doctorOptions) int {
	if len(args) != 0 {
		fail("doctor does not take package or group arguments")
		return 2
	}
	problems := map[string]bool{}
	report := func(err error) { problems[err.Error()] = true }
	usable := inspectDeployment(opts, warn, report)
	if len(problems) == 0 {
		if !opts.quiet {
			fmt.Fprintln(stdout, out.green("belay: no layout problems found"))
		}
		return 0
	}
	for _, msg := range slices.Sorted(maps.Keys(problems)) {
		fail(msg)
	}
	if !usable {
		return 2
	}
	return 1
}

// inspectDeployment reports every problem it finds. It returns false when there
// is no repo to inspect.
func inspectDeployment(opts doctorOptions, warn func(*manifest.Config), report func(error)) bool {
	roots, runs, local, folding, err := doctorRepos(opts, warn, report)
	if err != nil {
		// Already reported. Inspecting without those settings would mislead.
		return true
	}
	vars := render.CheckVars(report, varsDirs(roots, opts.localConfig, opts.noLocal)...)
	if len(roots) == 0 {
		return false
	}
	home := opts.home
	if home == "" {
		home = os.Getenv("HOME")
	}
	if home == "" {
		report(fmt.Errorf("--home is required when $HOME is unset"))
		return true
	}
	home, err = filepath.Abs(home)
	if err != nil {
		report(err)
		return true
	}
	if len(runs) > 0 || len(localLinks(local)) > 0 {
		layout := plan.Doctor(plan.Options{Repos: repoSpecs(runs), Folding: folding, Home: home, LocalLinks: localLinks(local), LocalShared: explicitRepoShared(opts.dirs, local), LocalInclude: explicitRepoInclude(opts.dirs, local), Vars: vars}, report)
		reportLayout(layout, home, opts.noForeign, report)
	}
	return true
}

func doctorRepos(opts doctorOptions, warn func(*manifest.Config), report func(error)) ([]string, []repoRun, *manifest.Config, []plan.RepoSpec, error) {
	var local *manifest.Config
	localPath := localConfigPath(opts.localConfig)
	if !opts.noLocal {
		var err error
		local, err = manifest.LoadLocal(localPath)
		if err != nil {
			report(err)
			if errors.Is(err, manifest.ErrRemoved) {
				return nil, nil, nil, nil, err
			}
		}
	}
	warn(local)
	active := chooseProfile(opts.profile, localPath, local)
	cfgHome := configHome()
	roots, err := repoRoots(opts.dirs, local, cfgHome, targetHome(opts.home), report)
	if err != nil {
		report(err)
	}
	if len(roots) > 1 && hasGroupLinks(local) {
		report(errGroupLinks)
		local = withoutGroupLinks(local)
	}
	runs, err := repoRuns(roots, local, active.name, repoRunOptions{home: cfgHome, explicitRepos: len(opts.dirs) > 0, warn: warn, report: report})
	if errors.Is(err, manifest.ErrRemoved) {
		return nil, nil, nil, nil, err
	}
	if err != nil {
		report(err)
	}
	if err := active.validate(runs, len(opts.dirs) > 0); err != nil {
		report(err)
	}
	return roots, runs, local, foldingRepos(opts.dirs, roots, local, cfgHome, targetHome(opts.home)), nil
}

func withoutGroupLinks(local *manifest.Config) *manifest.Config {
	cfg := *local
	cfg.Optional = maps.Clone(local.Optional)
	for name, group := range cfg.Optional {
		group.Links = nil
		cfg.Optional[name] = group
	}
	return &cfg
}

func reportLayout(layout *plan.Report, home string, noForeign bool, report func(error)) {
	badLink := map[string]bool{}
	for _, link := range layout.Links {
		if link.Dangling || !link.Managed() {
			if !noForeign || link.Managed() {
				report(fmt.Errorf("%s", formatObservedLink(link, home, painter{})))
			}
			badLink[link.Target] = true
		}
	}
	for _, a := range layout.Actions {
		switch {
		case a.IsConflict() && !badLink[a.Target], a.Type == plan.Missing:
			report(fmt.Errorf("%s: %s", a.Type, formatAction(a, home, painter{})))
		}
	}
}
