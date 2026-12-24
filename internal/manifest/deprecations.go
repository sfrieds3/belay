package manifest

import (
	"slices"

	"github.com/BurntSushi/toml"
)

// Deprecations returns migration messages for legacy keys in this config file.
// Merging configs does not merge these diagnostics.
func (c *Config) Deprecations() []string {
	if c == nil {
		return nil
	}
	return c.deprecations
}

func deprecations(md toml.MetaData, local bool) []string {
	var notes []string
	add := func(note string) {
		if !slices.Contains(notes, note) {
			notes = append(notes, note)
		}
	}
	if local && md.IsDefined("repo") {
		add(`local repo key is deprecated; use top-level repos = ["PATH"] in the local config`)
	}
	if local && md.IsDefined("profiles") {
		add(`local [profiles.NAME] is deprecated; define [profiles.NAME] using with = ["GROUP"] in .belay/config.toml and select it with profile = "NAME" in the local config`)
	}
	for _, key := range md.Keys() {
		switch {
		case len(key) == 3 && key[0] == "profiles" && key[2] == "packages":
			add(`profile packages is deprecated; put non-default packages in [optional.GROUP] and list the groups in [profiles.NAME] using with = ["GROUP"] in .belay/config.toml`)
		case len(key) == 3 && key[0] == "profiles" && key[2] == "repos":
			add(`profile repos is deprecated; use top-level repos = ["PATH", ...] in the local config or -C PATH for one run`)
		case isHostnameCondition(key):
			add(`when.hostname is deprecated; list the group in [profiles.NAME] using with = ["GROUP"] in .belay/config.toml and set profile = "NAME" in the local config`)
		}
		if local {
			addLinkDeprecation(key, add)
		}
	}
	return notes
}

func isHostnameCondition(key toml.Key) bool {
	if len(key) == 6 && key[0] == "projects" {
		key = key[2:]
	}
	return len(key) == 4 && key[0] == "optional" && key[2] == "when" && key[3] == "hostname"
}

func addLinkDeprecation(key toml.Key, add func(string)) {
	switch {
	case len(key) == 3 && key[0] == "projects" && key[2] == "links":
		add(`local [projects."PATH".links] is deprecated; use top-level [links] in the local config with absolute or ~/... sources`)
	case len(key) == 5 && key[0] == "projects" && key[2] == "optional" && key[4] == "links":
		add(`local [projects."PATH".optional.NAME.links] is deprecated; use top-level [links] in the local config for machine-only links, or [optional.NAME.links] in .belay/config.toml for links that come with the group`)
	case len(key) == 3 && key[0] == "optional" && key[2] == "links":
		add(`local [optional.NAME.links] is deprecated; use top-level [links] in the local config for machine-only links, or [optional.NAME.links] in .belay/config.toml for links that come with the group`)
	}
}
