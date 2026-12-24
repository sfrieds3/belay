package apply

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/sfrieds3/belay/internal/manageddir"
	"github.com/sfrieds3/belay/internal/plan"
)

// makeDir marks the requested directory only when we actually create it.
// MkdirAll on the parent retains the existing behavior for missing ancestors.
// An existing directory keeps its mode.
func makeDir(path string, mode os.FileMode) error {
	if mode == 0 {
		mode = 0o755
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.Mkdir(path, mode); err != nil {
		if os.IsExist(err) {
			return os.MkdirAll(path, mode)
		}
		return err
	}
	manageddir.Mark(path)
	return nil
}

func unlink(a plan.Action, p *plan.Plan) error {
	real, err := plan.UnlinkParentIsReal(a)
	if err != nil {
		return err
	}
	if !real {
		return fmt.Errorf("refusing to unlink through a missing or non-directory parent")
	}
	if a.Type == plan.RemoveDir {
		return manageddir.Remove(a.Target)
	}
	if a.Source == "" {
		return fmt.Errorf("refusing to unlink without an expected destination")
	}
	return prune(a.Target, a.Source, p)
}
