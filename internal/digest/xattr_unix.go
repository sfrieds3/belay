//go:build darwin || linux

package digest

import (
	"io/fs"
	"os"
	"runtime"

	"golang.org/x/sys/unix"
)

// name returns the platform's attribute name; Linux only lets users set the
// user namespace.
func name(suffix string) string {
	if runtime.GOOS == "darwin" {
		return "com.belay." + suffix
	}
	return "user.belay." + suffix
}

func read(path string) (string, bool) {
	var value [64]byte
	n, err := unix.Lgetxattr(path, name("digest"), value[:])
	if err != nil {
		return "", false
	}
	return string(value[:n]), true
}

// Record notes that belay wrote content to the regular file at path. Setting
// an attribute needs write permission, which a read-only file lacks, so it is
// granted for the moment.
func Record(path string, content []byte, mode fs.FileMode) (err error) {
	if Matches(path, content) {
		return nil
	}
	if mode&0o200 == 0 {
		if err := os.Chmod(path, mode|0o200); err != nil {
			return err
		}
		defer func() {
			if restore := os.Chmod(path, mode); err == nil {
				err = restore
			}
		}()
	}
	return unix.Lsetxattr(path, name("digest"), []byte(sum(content)), 0)
}

// Tracks reports whether dir's files all had records when last written.
func Tracks(dir string) bool {
	var value [1]byte
	_, err := unix.Lgetxattr(dir, name("digests"), value[:])
	return err == nil
}

// Track marks dir as tracking digests, or removes the mark. Failure leaves the
// directory untracked, which only means edits are not detected.
func Track(dir string, on bool) {
	if on {
		_ = unix.Lsetxattr(dir, name("digests"), []byte{1}, 0)
		return
	}
	_ = unix.Lremovexattr(dir, name("digests"))
}
