package main

import "github.com/sfrieds3/belay/internal/manifest"

// inheritedProfileDefined is independent of profile validation: an explicit
// repo scope may ignore an unavailable inherited profile, but its defaults
// are not a complete machine selection and must not trigger convergence.
func inheritedProfileDefined(local *manifest.Config, runs []repoRun) bool {
	if local == nil || local.Profile == "" {
		return true
	}
	if _, ok := local.Profiles[local.Profile]; ok {
		return true
	}
	for _, r := range runs {
		if _, ok := r.Config.Profiles[local.Profile]; ok {
			return true
		}
	}
	return false
}
