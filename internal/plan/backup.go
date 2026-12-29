package plan

import (
	"fmt"
	"io/fs"
	"os"
)

// backupConflict handles only an occupied link target, not a conflict at a
// required real directory or a missing source.
func (p *planner) backupConflict(link linkEntry, info fs.FileInfo, detail string) (*Action, error) {
	a := &Action{Type: Conflict, Target: link.target, Detail: detail}
	if !p.backup || !(info.Mode().IsRegular() || info.IsDir() || info.Mode()&os.ModeSymlink != 0) {
		a.Blockage = p.occupant(link, info)
		return a, nil
	}
	if pathWithin(link.source, link.target) {
		a.Detail = "cannot back up a target that contains its link source"
		return a, nil
	}

	base := link.target + ".belay-bak"
	for n := 0; ; n++ {
		path := base
		if n > 0 {
			path = fmt.Sprintf("%s.%d", base, n)
		}
		if p.l.nodes[path] != nil || p.l.real[path] {
			continue
		}
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			return &Action{Type: Backup, Target: link.target, Source: link.source, BackupPath: path,
				Detail: "move aside to " + Abbrev(path, p.home)}, nil
		} else if err != nil {
			a.Detail = fmt.Sprintf("cannot choose a backup path: %v", err)
			return a, nil
		}
	}
}
