package manifest

import (
	"strings"
	"testing"
)

func TestHooksConfig(t *testing.T) {
	cfg, err := Parse("[hooks.demo]\npost = [\"echo one\"]\nalways = [\"echo two\"]\n")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(cfg.Hooks["demo"].Post, ","); got != "echo one" {
		t.Errorf("post = %q", got)
	}
	if got := strings.Join(cfg.Hooks["demo"].Always, ","); got != "echo two" {
		t.Errorf("always = %q", got)
	}

	local, err := ParseLocal("[hooks.demo]\npost = [\"echo local\"]\n")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Merge(local)
	if got := strings.Join(cfg.Hooks["demo"].Post, ","); got != "echo one,echo local" {
		t.Errorf("merged post = %q, want both commands", got)
	}
	if got := strings.Join(cfg.Hooks["demo"].Always, ","); got != "echo two" {
		t.Errorf("merged always = %q", got)
	}
}

func TestHooksValidation(t *testing.T) {
	for _, text := range []string{
		"[hooks.\"a/b\"]\npost = [\"echo\"]\n",
		"[hooks]\n\"\" = { post = [\"echo\"] }\n",
		"[hooks.demo]\npost = [\"\"]\n",
		"[hooks.demo]\nalways = [\"  \"]\n",
	} {
		if _, err := Parse(text); err == nil {
			t.Errorf("Parse(%q) succeeded, want an error", text)
		}
	}
}
