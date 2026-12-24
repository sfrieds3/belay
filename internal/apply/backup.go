package apply

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/sfrieds3/belay/internal/plan"
)

func backup(a plan.Action, roots []string, p *plan.Plan) error {
	if a.BackupPath == "" || filepath.Dir(a.BackupPath) != filepath.Dir(a.Target) {
		return fmt.Errorf("backup path must be beside target")
	}
	if err := checkBackupTarget(a.Target, roots, p); err != nil {
		return err
	}
	if _, err := os.Stat(a.Source); err != nil {
		return fmt.Errorf("link source unavailable: %w", err)
	}
	return moveAside(a.Target, a.BackupPath, func() error {
		// A config link's source might itself depend on the displaced entry.
		if _, err := os.Stat(a.Source); err != nil {
			return fmt.Errorf("link source unavailable after backup: %w", err)
		}
		return link(a.Target, a.Source, roots)
	})
}

func checkBackupTarget(target string, roots []string, p *plan.Plan) error {
	info, err := os.Lstat(target)
	if err != nil {
		return err
	}
	mode := info.Mode()
	switch {
	case mode&os.ModeSymlink != 0:
		own, err := ownLink(target, p)
		if err != nil {
			return err
		}
		if own {
			return fmt.Errorf("refusing to back up a managed symlink")
		}
	case mode.IsDir():
		dir, err := filepath.EvalSymlinks(target)
		if err != nil {
			return err
		}
		for _, root := range roots {
			real, err := filepath.EvalSymlinks(root)
			if err != nil {
				return err
			}
			if withinAny(real, []string{dir}) {
				return fmt.Errorf("refusing to back up a directory that contains repo %s", root)
			}
		}
	case !mode.IsRegular():
		return fmt.Errorf("refusing to back up a special file")
	}
	return nil
}

// moveAside never replaces an existing backup, even if it appeared after
// planning. If rollback cannot restore the original name without clobbering
// another entry, the original stays at the backup path and we report it.
func moveAside(target, path string, install func() error) error {
	if err := renameExclusive(target, path); err != nil {
		return fmt.Errorf("move to backup %s: %w", path, err)
	}
	if err := install(); err != nil {
		if restoreErr := renameExclusive(path, target); restoreErr != nil {
			return errors.Join(err, fmt.Errorf("could not restore original from %s: %w", path, restoreErr))
		}
		return err
	}
	return nil
}
