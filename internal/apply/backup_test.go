package apply

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sfrieds3/belay/internal/plan"
)

func TestBackupLinkFailureRollsBack(t *testing.T) {
	linkErr := errors.New("link failed")
	for _, occupied := range []bool{false, true} {
		dir := t.TempDir()
		target, backupPath := filepath.Join(dir, "entry"), filepath.Join(dir, "entry.belay-bak")
		write(t, target, "original")
		err := moveAside(target, backupPath, func() error {
			if occupied {
				write(t, target, "concurrent entry")
			}
			return linkErr
		})
		if !errors.Is(err, linkErr) {
			t.Fatalf("occupied=%t: lost link failure: %v", occupied, err)
		}
		if occupied {
			if !strings.Contains(err.Error(), backupPath) || readFile(t, backupPath) != "original" || readFile(t, target) != "concurrent entry" {
				t.Fatalf("rollback clobbered an entry or lost the backup location: %v", err)
			}
		} else if _, err := os.Lstat(backupPath); !os.IsNotExist(err) || readFile(t, target) != "original" {
			t.Fatalf("original was not restored: %v", err)
		}
	}
}

func TestBackupStalePlanRefusesNewBackupEntry(t *testing.T) {
	dir := t.TempDir()
	target, backupPath := filepath.Join(dir, "entry"), filepath.Join(dir, "entry.belay-bak")
	write(t, target, "original")
	// Even a dangling symlink occupies the previewed backup name.
	symlink(t, "missing", backupPath)
	err := moveAside(target, backupPath, func() error {
		t.Error("attempted to link after failing to move the target")
		return nil
	})
	if !errors.Is(err, os.ErrExist) || readFile(t, target) != "original" {
		t.Fatalf("overwrote existing backup or moved target: %v", err)
	}
	if dest, err := os.Readlink(backupPath); err != nil || dest != "missing" {
		t.Fatalf("existing backup changed: %q, %v", dest, err)
	}
}

func TestBackupStalePlanRefusesManagedLink(t *testing.T) {
	repo, home := t.TempDir(), t.TempDir()
	source, target := filepath.Join(repo, "demo", "dot-entry"), filepath.Join(home, ".entry")
	write(t, source, "repo")
	symlink(t, source, target)
	path := target + ".belay-bak"
	res := runActions(t, []plan.Action{{Type: plan.Backup, Target: target, Source: source, BackupPath: path}}, []string{repo})
	if len(res.Errors) != 1 || !strings.Contains(res.Errors[0].Error(), "managed symlink") {
		t.Fatalf("did not refuse managed link: %+v", res)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("made a backup anyway: %v", err)
	}
}
