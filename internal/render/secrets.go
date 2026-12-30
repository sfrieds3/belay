package render

import (
	"fmt"
	"strings"
)

// secretSuffix marks a variable file, NAME.secret.toml, whose values belong to
// the set NAME and are kept out of diffs.
const secretSuffix = ".secret"

// Placeholder stands in for every secret value when finding where templates
// put them.
const Placeholder = "__belay_secret__"

// Secrets are the key paths, set name first, that came from secret files.
type Secrets [][]string

func (s *Secrets) add(path []string, values map[string]any) {
	for key, value := range values {
		next := append(path[:len(path):len(path)], key)
		if sub, ok := value.(map[string]any); ok {
			s.add(next, sub)
			continue
		}
		*s = append(*s, next)
	}
}

// Values lists the text of every secret in sets, one entry per line of it.
// Booleans are left out: they hide nothing and match too much.
func (s Secrets) Values(sets map[string]map[string]any) []string {
	var out []string
	var collect func(any)
	collect = func(v any) {
		switch v := v.(type) {
		case map[string]any:
			for _, sub := range v {
				collect(sub)
			}
		case []map[string]any:
			for _, sub := range v {
				collect(sub)
			}
		case []any:
			for _, sub := range v {
				collect(sub)
			}
		case bool:
		default:
			for _, line := range strings.Split(fmt.Sprint(v), "\n") {
				if line = strings.TrimSpace(line); line != "" {
					out = append(out, line)
				}
			}
		}
	}
	for _, path := range s {
		if table := lookupTable(sets, path); table != nil {
			collect(table[path[len(path)-1]])
		}
	}
	return out
}

// Mask returns a copy of sets with every secret replaced by Placeholder.
func (s Secrets) Mask(sets map[string]map[string]any) map[string]map[string]any {
	out := make(map[string]map[string]any, len(sets))
	for name, set := range sets {
		out[name] = clone(set)
	}
	for _, path := range s {
		table := lookupTable(out, path)
		if table == nil {
			continue
		}
		key := path[len(path)-1]
		if list, ok := table[key].([]any); ok {
			masked := make([]any, len(list))
			for i := range masked {
				masked[i] = Placeholder
			}
			table[key] = masked
		} else if _, ok := table[key]; ok {
			table[key] = Placeholder
		}
	}
	return out
}

// lookupTable returns the table holding the last key of path, or nil.
func lookupTable(sets map[string]map[string]any, path []string) map[string]any {
	table := sets[path[0]]
	for _, key := range path[1 : len(path)-1] {
		table, _ = table[key].(map[string]any)
	}
	return table
}

// clone copies the tables of a variable set; other values are shared.
func clone(table map[string]any) map[string]any {
	out := make(map[string]any, len(table))
	for key, value := range table {
		if sub, ok := value.(map[string]any); ok {
			value = clone(sub)
		}
		out[key] = value
	}
	return out
}
