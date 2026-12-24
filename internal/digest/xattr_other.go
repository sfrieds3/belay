//go:build !darwin && !linux

package digest

import (
	"errors"
	"io/fs"
)

func read(string) (string, bool)               { return "", false }
func Record(string, []byte, fs.FileMode) error { return errors.ErrUnsupported }
func Tracks(string) bool                       { return false }
func Track(string, bool)                       {}
