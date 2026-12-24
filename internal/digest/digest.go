// Package digest records what belay wrote into a generated directory, so a
// later edit can be told from a stale render. Like manageddir, the record lives
// on the files themselves in extended attributes, never in a state file.
package digest

import (
	"crypto/sha256"
	"encoding/hex"
)

func sum(content []byte) string {
	s := sha256.Sum256(content)
	return hex.EncodeToString(s[:])
}

// Recorded reports whether path carries a record at all.
func Recorded(path string) bool {
	_, ok := read(path)
	return ok
}

// Matches reports whether path carries the record of content.
func Matches(path string, content []byte) bool {
	recorded, ok := read(path)
	return ok && recorded == sum(content)
}

// Edited reports whether content, read from path, differs from what belay
// recorded there. A file without a record counts as edited in a tracking
// directory, because tools that replace a file by rename drop its attributes.
func Edited(dir, path string, content []byte) bool {
	if recorded, ok := read(path); ok {
		return recorded != sum(content)
	}
	return Tracks(dir)
}
