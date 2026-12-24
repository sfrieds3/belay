package plan

import (
	"io/fs"
	"path/filepath"
)

// alwaysReal lists the directories, relative to home, that no package ever
// links whole, keyed to the mode belay creates them with. Many programs keep
// their own files in these, credentials included: one link would conflict with
// what is already there, or send everything written later into the repo. The
// list is constant so the layout never depends on what exists in home. An
// explicit [links] entry naming one is still placed as written.
var alwaysReal = map[string]fs.FileMode{
	".config":                     0o755,
	".local":                      0o755,
	".local/bin":                  0o755,
	".local/share":                0o755,
	".local/state":                0o755,
	".ssh":                        0o700,
	".gnupg":                      0o700,
	"Library":                     0o755,
	"Library/Application Support": 0o755,
}

// alwaysRealMode looks target up in alwaysReal.
func (l *layout) alwaysRealMode(target string) (fs.FileMode, bool) {
	rel, err := filepath.Rel(l.home, target)
	if err != nil {
		return 0, false
	}
	mode, ok := alwaysReal[filepath.ToSlash(rel)]
	return mode, ok
}
