package main

import (
	"fmt"
	"strings"
)

// diffOp is one line of an edit script: ' ' kept, '-' removed, '+' added.
type diffOp struct {
	kind byte
	text string
}

// diffContext is how many unchanged lines surround a hunk.
const diffContext = 3

// lineDiff returns a unified diff from old to new, both named name. It returns
// an empty string when the texts are equal. Printed lines pass through mask,
// after comparing, so a changed secret still shows as a change.
func lineDiff(name, old, new string, mask func(string) string) string {
	ops := diffOps(splitLines(old), splitLines(new))
	spans := changeSpans(ops)
	if len(spans) == 0 {
		return ""
	}
	var out strings.Builder
	fmt.Fprintf(&out, "--- %s\n+++ %s\n", name, name)
	oldLine, newLine := 1, 1
	at := 0
	for _, s := range spans {
		start, end := max(0, s[0]-diffContext), min(len(ops), s[1]+diffContext)
		for _, op := range ops[at:start] {
			if op.kind != '+' {
				oldLine++
			}
			if op.kind != '-' {
				newLine++
			}
		}
		oldStart, newStart := oldLine, newLine
		oldCount, newCount := 0, 0
		for _, op := range ops[start:end] {
			if op.kind != '+' {
				oldCount++
			}
			if op.kind != '-' {
				newCount++
			}
		}
		fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
		for _, op := range ops[start:end] {
			out.WriteByte(op.kind)
			text, marker, unterminated := strings.Cut(op.text, "\n")
			if mask != nil {
				text = mask(text)
			}
			out.WriteString(text)
			if unterminated {
				out.WriteString("\n" + marker)
			}
			out.WriteByte('\n')
		}
		oldLine, newLine, at = oldStart+oldCount, newStart+newCount, end
	}
	return out.String()
}

// changeSpans returns the [start, end) ranges of ops holding changes.
func changeSpans(ops []diffOp) [][2]int {
	var spans [][2]int
	for i, op := range ops {
		if op.kind == ' ' {
			continue
		}
		if n := len(spans); n > 0 && i-diffContext <= spans[n-1][1]+diffContext {
			spans[n-1][1] = i
			continue
		}
		spans = append(spans, [2]int{i, i})
	}
	return spans
}

// diffOps returns a shortest edit script between a and b, preferring removals
// before additions at the same position.
func diffOps(a, b []string) []diffOp {
	n, m := len(a), len(b)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			switch {
			case a[i] == b[j]:
				lcs[i][j] = lcs[i+1][j+1] + 1
			case lcs[i+1][j] >= lcs[i][j+1]:
				lcs[i][j] = lcs[i+1][j]
			default:
				lcs[i][j] = lcs[i][j+1]
			}
		}
	}
	ops := make([]diffOp, 0, n+m)
	i, j := 0, 0
	for i < n && j < m {
		switch {
		case a[i] == b[j]:
			ops = append(ops, diffOp{' ', a[i]})
			i, j = i+1, j+1
		case lcs[i+1][j] >= lcs[i][j+1]:
			ops = append(ops, diffOp{'-', a[i]})
			i++
		default:
			ops = append(ops, diffOp{'+', b[j]})
			j++
		}
	}
	for ; i < n; i++ {
		ops = append(ops, diffOp{'-', a[i]})
	}
	for ; j < m; j++ {
		ops = append(ops, diffOp{'+', b[j]})
	}
	return ops
}

// splitLines splits text into lines without their terminators. A trailing
// newline does not produce an empty last line. A last line without one carries
// the unified diff marker, so it differs from the same line with one.
func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	body, terminated := strings.CutSuffix(text, "\n")
	lines := strings.Split(body, "\n")
	if !terminated {
		lines[len(lines)-1] += "\n\\ No newline at end of file"
	}
	return lines
}
