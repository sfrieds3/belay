package plan_test

import (
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/sfrieds3/belay/internal/manifest"
	"github.com/sfrieds3/belay/internal/plan"
)

func targets(t *testing.T, repo, home, config string) map[string]string {
	t.Helper()
	cfg, err := manifest.Parse(config)
	if err != nil {
		t.Fatal(err)
	}
	p, err := buildPlan(repo, home, cfg)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, a := range p.Actions {
		if a.Type != plan.Create || a.Source == "" {
			continue
		}
		target, err := filepath.Rel(home, a.Target)
		if err != nil {
			t.Fatal(err)
		}
		source, err := filepath.Rel(repo, a.Source)
		if err != nil {
			t.Fatal(err)
		}
		got[target] = source
	}
	return got
}

func TestIncludeNonDotEntries(t *testing.T) {
	tests := []struct {
		name   string
		files  []string
		config string
		want   map[string]string
	}{
		{
			name:  "ignored by default",
			files: []string{"demo/dot-rc", "demo/bin/tool", "demo/README.md"},
			want:  map[string]string{".rc": "demo/dot-rc"},
		},
		{
			name:   "included only, without dot entries",
			files:  []string{"demo/bin/dot-env", "demo/README.md"},
			config: `include = { demo = ["bin"] }`,
			want:   map[string]string{"bin/.env": "demo/bin/dot-env"},
		},
		{
			name:   "shared between packages",
			files:  []string{"demo/bin/a", "example/bin/b", "example/dot-rc"},
			config: `include = { demo = ["bin"], example = ["bin"] }`,
			want:   map[string]string{"bin/a": "demo/bin/a", "bin/b": "example/bin/b", ".rc": "example/dot-rc"},
		},
		{
			name:   "alternate matched by deploy name",
			files:  []string{"demo/notes##host.nowhere", "demo/notes"},
			config: `include = { demo = ["notes"] }`,
			want:   map[string]string{"notes": "demo/notes"},
		},
		{
			name:  "included dir with dot entries is not a nested package",
			files: []string{"demo/bin/dot-env"},
			config: `include = { demo = ["bin"] }
[optional.demo]
when = { os = "` + runtime.GOOS + `" }`,
			want: map[string]string{"bin/.env": "demo/bin/dot-env"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo, home := setup(t)
			for _, f := range tt.files {
				write(t, filepath.Join(repo, f), "x")
			}
			got := targets(t, repo, home, tt.config)
			if len(got) != len(tt.want) {
				t.Fatalf("got %v, want %v", got, tt.want)
			}
			for target, source := range tt.want {
				if got[target] != source {
					t.Fatalf("got %v, want %v", got, tt.want)
				}
			}
		})
	}
}

func TestIncludeErrors(t *testing.T) {
	for _, entry := range []string{"", "a/b", ".", "..", ".rc", "dot-rc", "a##os.linux", "a.tmpl"} {
		if _, err := manifest.Parse(`include = { demo = ["` + entry + `"] }`); err == nil {
			t.Errorf("entry %q: want error", entry)
		}
	}
	repo, home := setup(t)
	write(t, filepath.Join(repo, "demo/dot-rc"), "x")
	for _, text := range []string{`include = { demo = ["bin"] }`, `include = { nope = ["bin"] }`} {
		cfg, err := manifest.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := buildPlan(repo, home, cfg); err == nil || !strings.Contains(err.Error(), "matches nothing") {
			t.Errorf("%s: err = %v", text, err)
		}
	}
}
