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

// deprecations lists warnings for settings that still work but are going away.
// Removed settings are in removed.go.
func deprecations(md toml.MetaData, local bool) []string {
	if !local {
		return nil
	}
	var notes []string
	add := func(note string) {
		if !slices.Contains(notes, note) {
			notes = append(notes, note)
		}
	}
	for _, key := range md.Keys() {
		addLinkDeprecation(key, add)
	}
	return notes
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
