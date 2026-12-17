package selection

import "testing"

type p14Case struct {
	name  string
	lines []string
	sel   Selection
	want  string
}

func p14Sel(start, end Position) Selection {
	return Selection{Start: start, End: end, HasContent: true}
}

func p14Pos(row, col int) Position { return Position{Row: row, Col: col} }

var p14Lines = []string{"alpha", "bravo", "charlie"}

var p14Cases = []p14Case{
	{"empty selection", p14Lines, Selection{Start: p14Pos(0, 0), End: p14Pos(2, 3)}, ""},
	{"active only", p14Lines, Selection{Start: p14Pos(0, 1), End: p14Pos(0, 4), Active: true}, "lph"},
	{"content only", p14Lines, p14Sel(p14Pos(0, 1), p14Pos(0, 4)), "lph"},
	{"single row full", p14Lines, p14Sel(p14Pos(1, 0), p14Pos(1, 5)), "bravo"},
	{"multi row", p14Lines, p14Sel(p14Pos(0, 3), p14Pos(2, 2)), "ha\nbravo\nch"},
	{"reversed rows", p14Lines, p14Sel(p14Pos(2, 2), p14Pos(0, 3)), "ha\nbravo\nch"},
	{"reversed cols", p14Lines, p14Sel(p14Pos(1, 4), p14Pos(1, 1)), "rav"},
	{"start == end", p14Lines, p14Sel(p14Pos(1, 2), p14Pos(1, 2)), ""},
	{"end col 0", p14Lines, p14Sel(p14Pos(0, 0), p14Pos(1, 0)), "alpha\n"},
	{"end col past line", p14Lines, p14Sel(p14Pos(0, 2), p14Pos(0, 99)), "pha"},
	{"start col past line", p14Lines, p14Sel(p14Pos(0, 9), p14Pos(1, 2)), "\nbr"},
	{"end col one past line", p14Lines, p14Sel(p14Pos(0, 2), p14Pos(0, 6)), "pha"},
	{"start col one past line", p14Lines, p14Sel(p14Pos(0, 6), p14Pos(1, 2)), "\nbr"},
	{"both cols past line", p14Lines, p14Sel(p14Pos(0, 7), p14Pos(0, 9)), ""},
	{"end row past lines", p14Lines, p14Sel(p14Pos(1, 3), p14Pos(9, 4)), "vo\nchar"},
	{"end row past, col past", p14Lines, p14Sel(p14Pos(2, 1), p14Pos(9, 99)), "harlie"},
	{"start row = len", p14Lines, p14Sel(p14Pos(3, 0), p14Pos(4, 1)), ""},
	{"start row past", p14Lines, p14Sel(p14Pos(7, 0), p14Pos(8, 1)), ""},
	{"no lines", nil, p14Sel(p14Pos(0, 0), p14Pos(0, 1)), ""},
	{"empty middle line", []string{"ab", "", "cd"}, p14Sel(p14Pos(0, 0), p14Pos(2, 1)), "ab\n\nc"},
	{"multi-byte runes", []string{"héllo wörld"}, p14Sel(p14Pos(0, 1), p14Pos(0, 8)), "éllo wö"},
	{"wide runes", []string{"日本語テキスト", "x"}, p14Sel(p14Pos(0, 2), p14Pos(1, 1)), "語テキスト\nx"},
	{"ansi kept as text", []string{"\x1b[1mbold"}, p14Sel(p14Pos(0, 0), p14Pos(0, 4)), "\x1b[1m"},
}

func TestChar_P14_ExtractText(t *testing.T) {
	for _, tc := range p14Cases {
		sel := tc.sel
		if got := sel.ExtractText(tc.lines); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
		if sel != tc.sel {
			t.Errorf("%s: selection changed to %+v", tc.name, sel)
		}
	}
}

func p14Panics(fn func()) (panicked bool) {
	defer func() { panicked = recover() != nil }()
	fn()
	return false
}

func TestChar_P14_ExtractTextNegativePanics(t *testing.T) {
	for _, sel := range []Selection{
		p14Sel(p14Pos(0, -1), p14Pos(0, 3)),
		p14Sel(p14Pos(-1, 0), p14Pos(1, 2)),
		p14Sel(p14Pos(0, 2), p14Pos(0, -1)),
	} {
		sel := sel
		if !p14Panics(func() { sel.ExtractText(p14Lines) }) {
			t.Errorf("%+v: no panic", sel)
		}
	}
	negEnd := p14Sel(p14Pos(0, 2), p14Pos(1, -1))
	if got := negEnd.ExtractText(p14Lines); got != "pha\n" {
		t.Errorf("negative end col on a later row: got %q", got)
	}
}
