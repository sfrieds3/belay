//go:build !darwin && !linux

package apply

import "errors"

func renameExclusive(string, string) error { return errors.ErrUnsupported }
