package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"unicode"
)

func (a *app) printJSON(v any) error {
	e := json.NewEncoder(a.out)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	return e.Encode(v)
}

// clean removes control characters, so text stored in YNAB (such as an
// imported payee name) cannot send escape sequences to the terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		// Joiners build emoji, so they are kept. Other format characters
		// can reorder or hide text.
		if unicode.IsControl(r) || (unicode.Is(unicode.Cf, r) && r != '\u200d') {
			return -1
		}
		return r
	}, s)
}

// width estimates how many terminal columns s takes.
func width(s string) int {
	n, last := 0, 0
	joined := false
	for _, r := range s {
		before := n
		switch {
		case r == '\u200d':
			joined = true
			continue
		case r == '\ufe0f':
			// Asks for the wide emoji form of the character before it.
			if last == 1 {
				n++
				last = 2
			}
			continue
		case unicode.Is(unicode.Mn, r), r >= 0x1F3FB && r <= 0x1F3FF:
		case joined:
		case r >= 0x1100 && r <= 0x115F, r >= 0x2E80 && r <= 0xA4CF, r >= 0xAC00 && r <= 0xD7A3,
			r >= 0xF900 && r <= 0xFAFF, r >= 0xFF00 && r <= 0xFF60, r >= 0x1F300 && r <= 0x1FAFF:
			n += 2
		default:
			n++
		}
		last = n - before
		joined = false
	}
	return n
}

type table struct {
	head  []string // a leading ">" right-aligns the column
	rows  [][]string
	total []string
}

func (t *table) add(cells ...string) { t.rows = append(t.rows, cells) }

func (t *table) print(w io.Writer) {
	if len(t.rows) == 0 {
		fmt.Fprintln(w, "Nothing to show.")
		return
	}
	right := make([]bool, len(t.head))
	head := make([]string, len(t.head))
	for i, h := range t.head {
		head[i], right[i] = strings.CutPrefix(h, ">")
	}
	lines := append([][]string{head}, t.rows...)
	if t.total != nil {
		lines = append(lines, t.total)
	}
	widths := make([]int, len(head))
	for _, line := range lines {
		for i := range line {
			line[i] = clean(line[i])
			widths[i] = max(widths[i], width(line[i]))
		}
	}
	for n, line := range lines {
		if t.total != nil && n == len(lines)-1 {
			rule := 2 * (len(widths) - 1)
			for _, x := range widths {
				rule += x
			}
			fmt.Fprintln(w, strings.Repeat("-", rule))
		}
		var b strings.Builder
		for i, cell := range line {
			if i > 0 {
				b.WriteString("  ")
			}
			pad := strings.Repeat(" ", widths[i]-width(cell))
			if right[i] {
				b.WriteString(pad + cell)
			} else {
				b.WriteString(cell + pad)
			}
		}
		fmt.Fprintln(w, strings.TrimRight(b.String(), " "))
	}
}

func yesNo(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
