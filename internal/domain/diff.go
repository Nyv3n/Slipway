package domain

import (
	"strconv"
	"strings"
)

// diffContext is the number of unchanged lines shown around each change (as in `diff -u`).
const diffContext = 3

type editKind uint8

const (
	editEqual editKind = iota
	editDelete
	editInsert
)

// edit is one line of the edit script: a line of a (equal/delete) or of b (insert).
type edit struct {
	kind editKind
	a, b int // line indexes in a and b at this point of the script
}

// UnifiedDiff returns a unified diff (`diff -u` format, 3 lines of context) turning oldText into
// newText, labelled with oldName and newName. Equal texts yield "". The line diff is Myers' O(ND)
// algorithm in its linear-space form, so memory stays O(N) even for completely different texts.
func UnifiedDiff(oldName, newName, oldText, newText string) string {
	if oldText == newText {
		return ""
	}
	a, b := splitLines(oldText), splitLines(newText)
	ai, bi := internLines(a, b)
	d := &differ{a: ai, b: bi}
	d.script = make([]edit, 0, len(a)+len(b))
	if shareLines(ai, bi) {
		d.diff(0, len(ai), 0, len(bi))
	} else { // a full rewrite: skip the O(ND) search, whose worst case this is
		d.diff(0, len(ai), 0, 0)
		d.diff(len(ai), len(ai), 0, len(bi))
	}
	return formatUnified(oldName, newName, a, b, d.script)
}

func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(s, "\n"), "\n")
}

// internLines maps lines to small integers so comparisons in the hot loop are integer compares.
func internLines(a, b []string) ([]int, []int) {
	ids := make(map[string]int, len(a)+len(b))
	conv := func(lines []string) []int {
		out := make([]int, len(lines))
		for i, l := range lines {
			id, ok := ids[l]
			if !ok {
				id = len(ids)
				ids[l] = id
			}
			out[i] = id
		}
		return out
	}
	return conv(a), conv(b)
}

// shareLines reports whether a and b have any line in common (ids are dense from internLines).
func shareLines(a, b []int) bool {
	inA := make([]bool, len(a)+len(b))
	for _, id := range a {
		inA[id] = true
	}
	for _, id := range b {
		if inA[id] {
			return true
		}
	}
	return false
}

type differ struct {
	a, b   []int
	v1, v2 []int // reused forward/backward frontier buffers
	script []edit
}

// diff appends the edit script for a[alo:ahi] -> b[blo:bhi].
func (d *differ) diff(alo, ahi, blo, bhi int) {
	// Common prefix and suffix need no search.
	for alo < ahi && blo < bhi && d.a[alo] == d.b[blo] {
		d.script = append(d.script, edit{editEqual, alo, blo})
		alo++
		blo++
	}
	var suffix int
	for ahi > alo && bhi > blo && d.a[ahi-1] == d.b[bhi-1] {
		ahi--
		bhi--
		suffix++
	}
	switch {
	case alo == ahi:
		for j := blo; j < bhi; j++ {
			d.script = append(d.script, edit{editInsert, alo, j})
		}
	case blo == bhi:
		for i := alo; i < ahi; i++ {
			d.script = append(d.script, edit{editDelete, i, blo})
		}
	default:
		x, y := d.middleSnake(alo, ahi, blo, bhi)
		d.diff(alo, x, blo, y)
		d.diff(x, ahi, y, bhi)
	}
	for k := range suffix {
		d.script = append(d.script, edit{editEqual, ahi + k, bhi + k})
	}
}

// middleSnake finds a split point (x, y) on an optimal edit path through the box, searching
// forward from the top-left and backward from the bottom-right until the paths overlap.
func (d *differ) middleSnake(alo, ahi, blo, bhi int) (int, int) {
	n, m := ahi-alo, bhi-blo
	maxD := (n + m + 1) / 2
	off := maxD
	size := 2*maxD + 2
	if cap(d.v1) < size {
		d.v1, d.v2 = make([]int, size), make([]int, size)
	}
	v1, v2 := d.v1[:size], d.v2[:size]
	for i := range v1 {
		v1[i], v2[i] = -1, -1
	}
	v1[off+1], v2[off+1] = 0, 0
	delta := n - m
	front := delta%2 != 0
	var k1start, k1end, k2start, k2end int
	for e := range maxD {
		for k1 := -e + k1start; k1 <= e-k1end; k1 += 2 {
			i := off + k1
			var x1 int
			if k1 == -e || k1 != e && v1[i-1] < v1[i+1] {
				x1 = v1[i+1]
			} else {
				x1 = v1[i-1] + 1
			}
			y1 := x1 - k1
			for x1 < n && y1 < m && d.a[alo+x1] == d.b[blo+y1] {
				x1++
				y1++
			}
			v1[i] = x1
			switch {
			case x1 > n:
				k1end += 2
			case y1 > m:
				k1start += 2
			case front:
				if j := off + delta - k1; j >= 0 && j < size && v2[j] != -1 && x1 >= n-v2[j] {
					return alo + x1, blo + y1
				}
			}
		}
		for k2 := -e + k2start; k2 <= e-k2end; k2 += 2 {
			j := off + k2
			var x2 int
			if k2 == -e || k2 != e && v2[j-1] < v2[j+1] {
				x2 = v2[j+1]
			} else {
				x2 = v2[j-1] + 1
			}
			y2 := x2 - k2
			for x2 < n && y2 < m && d.a[ahi-x2-1] == d.b[bhi-y2-1] {
				x2++
				y2++
			}
			v2[j] = x2
			switch {
			case x2 > n:
				k2end += 2
			case y2 > m:
				k2start += 2
			case !front:
				if i := off + delta - k2; i >= 0 && i < size && v1[i] != -1 {
					x1 := v1[i]
					y1 := off + x1 - i
					if x1 >= n-x2 {
						return alo + x1, blo + y1
					}
				}
			}
		}
	}
	// Unreachable for non-empty boxes (the paths always meet by maxD); fall back to a full
	// replacement split, which is still a correct (if not minimal) script.
	return ahi, blo
}

// formatUnified renders an edit script as unified diff hunks.
func formatUnified(oldName, newName string, a, b []string, script []edit) string {
	var out strings.Builder
	out.WriteString("--- " + oldName + "\n+++ " + newName + "\n")
	for i := 0; i < len(script); {
		// Find the next change.
		for i < len(script) && script[i].kind == editEqual {
			i++
		}
		if i == len(script) {
			break
		}
		start := max(i-diffContext, 0)
		// Extend the hunk while changes are separated by at most 2*context equal lines.
		end := i
		for end < len(script) {
			if script[end].kind != editEqual {
				end++
				continue
			}
			run := end
			for run < len(script) && script[run].kind == editEqual {
				run++
			}
			if run == len(script) || run-end > 2*diffContext {
				end = min(end+diffContext, len(script))
				break
			}
			end = run
		}
		writeHunk(&out, a, b, script[start:end])
		i = end
	}
	return out.String()
}

func writeHunk(out *strings.Builder, a, b []string, h []edit) {
	var na, nb int
	for _, e := range h {
		switch e.kind {
		case editEqual:
			na++
			nb++
		case editDelete:
			na++
		case editInsert:
			nb++
		}
	}
	out.WriteString("@@ -" + hunkRange(h[0].a, na) + " +" + hunkRange(h[0].b, nb) + " @@\n")
	for _, e := range h {
		switch e.kind {
		case editEqual:
			out.WriteString(" " + a[e.a] + "\n")
		case editDelete:
			out.WriteString("-" + a[e.a] + "\n")
		case editInsert:
			out.WriteString("+" + b[e.b] + "\n")
		}
	}
}

// hunkRange formats "start,count" with 1-based start; an empty range names the line before it.
func hunkRange(start0, count int) string {
	if count == 0 {
		return strconv.Itoa(start0) + ",0"
	}
	return strconv.Itoa(start0+1) + "," + strconv.Itoa(count)
}
