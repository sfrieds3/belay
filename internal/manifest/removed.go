package manifest

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

// ErrRemoved reports a config that uses removed settings. Such a config is
// never loaded without them: that would select something else.
var ErrRemoved = errors.New("removed settings")

// removedSettings maps each removed key (* is any name) to its replacement.
var removedSettings = []struct {
	key, fix  string
	localOnly bool // the key is still valid in a repo config
}{
	{key: "repo", fix: `use top-level repos = ["PATH"] in the local config`},
	{key: "profiles", localOnly: true, fix: `local [profiles.NAME] tables: define [profiles.NAME] with = ["GROUP"] in .belay/config.toml and keep only profile = "NAME" in the local config`},
	{key: "profiles.*.packages", fix: `mark packages that aren't for every machine as [optional.GROUP] and list those in [profiles.NAME] with = ["GROUP"] in .belay/config.toml`},
	{key: "profiles.*.repos", fix: `use top-level repos = ["PATH", ...] in the local config, or -C PATH for one run`},
	{key: "optional.*.when.hostname", fix: `replace the whole when condition: list the group in [profiles.NAME] with = ["GROUP"] in .belay/config.toml and set profile = "NAME" in the local config`},
}

// checkRemoved reports every removed setting the file uses.
func checkRemoved(md toml.MetaData, source string, local bool) error {
	var found []string
	for _, key := range md.Keys() {
		skip := 0
		if len(key) > 2 && strings.EqualFold(key[0], "projects") {
			skip = 2
		}
		for _, r := range removedSettings {
			want := strings.Split(r.key, ".")
			if r.localOnly && !local || len(key)-skip < len(want) {
				continue
			}
			// The decoder matches field names without regard to case.
			if !slices.EqualFunc(key[skip:skip+len(want)], want, func(k, w string) bool {
				return w == "*" || strings.EqualFold(k, w)
			}) {
				continue
			}
			line := fmt.Sprintf("\n  %s: %s", key[:skip+len(want)], r.fix)
			if !slices.Contains(found, line) {
				found = append(found, line)
			}
		}
	}
	if found == nil {
		return nil
	}
	return fmt.Errorf("%s: %w:%s", source, ErrRemoved, strings.Join(found, ""))
}
