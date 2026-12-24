// Package render turns .tmpl files into content using the machine and the
// configured variable sets.
package render

import (
	"bytes"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"text/template"

	"github.com/BurntSushi/toml"
)

// Context is the data one template sees. Every field is a property of the
// machine or of a file on disk, so rendering twice gives the same bytes.
type Context struct {
	OS       string // runtime.GOOS
	Arch     string // runtime.GOARCH
	Hostname string // os.Hostname(); empty matches nothing
	User     string // login name
	Home     string
	Vars     map[string]map[string]any // vars/<name>.toml -> .Vars.<name>.<key>
}

// Machine returns the context for the running machine, without vars.
func Machine(home string) Context {
	hostname, _ := os.Hostname()
	name := os.Getenv("USER")
	if name == "" {
		if u, err := user.Current(); err == nil {
			name = u.Username
		}
	}
	return Context{
		OS:       runtime.GOOS,
		Arch:     runtime.GOARCH,
		Hostname: hostname,
		User:     name,
		Home:     home,
	}
}

// LoadVars reads every <dir>/<name>.toml from each directory in order and
// merges it into the set of that name: later directories win, tables merge key
// by key recursively, and scalars or arrays are replaced whole. A missing
// directory is empty.
func LoadVars(dirs ...string) (map[string]map[string]any, error) {
	return loadVars(nil, dirs)
}

// CheckVars loads all valid sets while reporting every unreadable or invalid input.
func CheckVars(report func(error), dirs ...string) map[string]map[string]any {
	sets, _ := loadVars(report, dirs)
	return sets
}

func loadVars(report func(error), dirs []string) (map[string]map[string]any, error) {
	sets := map[string]map[string]any{}
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			if report == nil {
				return nil, err
			}
			report(err)
			continue
		}
		for _, e := range entries {
			file := e.Name()
			if e.IsDir() || !strings.HasSuffix(file, ".toml") {
				continue
			}
			set := strings.TrimSuffix(file, ".toml")
			if set == "" {
				continue
			}
			path := filepath.Join(dir, file)
			values, err := readVarSet(path)
			if err != nil {
				if report == nil {
					return nil, err
				}
				report(err)
				continue
			}
			if sets[set] == nil {
				sets[set] = map[string]any{}
			}
			merge(sets[set], values)
		}
	}
	return sets, nil
}

func readVarSet(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	values := map[string]any{}
	if err := toml.Unmarshal(data, &values); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return values, nil
}

// merge folds src onto dst: tables merge recursively, everything else replaces.
func merge(dst, src map[string]any) {
	for key, value := range src {
		if sub, ok := value.(map[string]any); ok {
			if cur, ok := dst[key].(map[string]any); ok {
				merge(cur, sub)
				continue
			}
		}
		dst[key] = value
	}
}

// Render reads the template at path and executes it with ctx.
func Render(path string, ctx Context) ([]byte, error) {
	return RenderFrom(path, ctx, os.ReadFile)
}

// RenderFrom lets the planner render through its read-only pending-move overlay.
func RenderFrom(path string, ctx Context, read func(string) ([]byte, error)) ([]byte, error) {
	data, err := read(path)
	if err != nil {
		return nil, err
	}
	return RenderText(path, string(data), ctx)
}

// RenderText executes template text. name appears in errors, so pass the
// template's path. A missing map key is an error, never an empty string.
func RenderText(name, text string, ctx Context) ([]byte, error) {
	tmpl, err := template.New(name).Option("missingkey=error").Parse(text)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, ctx); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
