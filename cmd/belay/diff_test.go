package main

import (
	"strings"
	"testing"
)

func TestLineDiff(t *testing.T) {
	tests := []struct {
		name     string
		old, new string
		want     []string
	}{
		{name: "equal", old: "a\nb\n", new: "a\nb\n"},
		{
			name: "change",
			old:  "a\nb\nc\n",
			new:  "a\nB\nc\n",
			want: []string{"@@ -1,3 +1,3 @@", " a", "-b", "+B", " c"},
		},
		{
			name: "add at end",
			old:  "a\n",
			new:  "a\nb\n",
			want: []string{"@@ -1,1 +1,2 @@", " a", "+b"},
		},
		{
			name: "from empty",
			old:  "",
			new:  "a\nb\n",
			want: []string{"@@ -1,0 +1,2 @@", "+a", "+b"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := lineDiff("demo", tt.old, tt.new, nil)
			if len(tt.want) == 0 {
				if got != "" {
					t.Fatalf("diff = %q, want none", got)
				}
				return
			}
			for _, line := range tt.want {
				if !strings.Contains(got, line+"\n") {
					t.Fatalf("diff missing %q:\n%s", line, got)
				}
			}
			if !strings.HasPrefix(got, "--- demo\n+++ demo\n") {
				t.Fatalf("diff headers:\n%s", got)
			}
		})
	}
}

func TestLineDiffHunksMerge(t *testing.T) {
	old := strings.Repeat("x\n", 20)
	new := "changed\n" + old[2:] + "tail\n"
	got := lineDiff("demo", old, new, nil)
	if n := strings.Count(got, "@@ "); n != 2 {
		t.Fatalf("hunks = %d, want 2 separate hunks:\n%s", n, got)
	}
}
