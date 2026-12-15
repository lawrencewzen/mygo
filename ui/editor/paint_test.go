package editor

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// A deletion bar's stripes keep to the content: those of lines whose
// height isn't a multiple of 4 continue one another's, a stripe across
// a join split between the two, and scrolling moves them with the lines.
func TestBarStripes(t *testing.T) {
	// spans returns the stripes, as [top, bottom) in the content, of
	// lines of heights hs from top, at screenY on the screen.
	spans := func(top float64, screenY float32, hs ...float32) [][2]float32 {
		var out [][2]float32
		y := screenY
		for _, h := range hs {
			barStripes(ui.Rect{X: 0, Y: y, W: 4, H: h}, top+float64(y-screenY), func(r ui.Rect) {
				a, b := r.Y-screenY+float32(top), r.Y+r.H-screenY+float32(top)
				if n := len(out); n > 0 && out[n-1][1] == a {
					out[n-1][1] = b // a stripe split at a join
					return
				}
				out = append(out, [2]float32{a, b})
			})
			y += h
		}
		return out
	}
	check := func(name string, got [][2]float32, from, to float32) {
		t.Helper()
		var want [][2]float32
		for y := float32(0); y < to; y += 4 {
			if a, b := max(y, from), min(y+2, to); b > a {
				want = append(want, [2]float32{a, b})
			}
		}
		if len(got) != len(want) {
			t.Fatalf("%s: stripes %v, want %v", name, got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("%s: stripes %v, want %v", name, got, want)
			}
		}
	}
	check("18", spans(0, 10, 18, 18, 18), 0, 54)
	check("19.5", spans(0, 10, 19.5, 19.5, 19.5), 0, 58.5)
	// Lines from 37 in the content, scrolled by 11.25 and by 12.
	check("scrolled", spans(37, 25.75, 19.5, 19.5), 37, 76)
	check("scrolled more", spans(37, 25, 19.5, 19.5), 37, 76)
}

func TestHideCaretMarker(t *testing.T) {
	buf := NewBuffer(strings.Repeat("line\n", 200))
	st := &State{
		Buffer:         buf,
		KeepScrollbars: true,
	}
	tt := ui.NewTester(func(c *ui.Context) {
		View(c, st).Fill().AutoFocus()
	}, 600, 400)
	// Place caret near the middle of the file while keeping scroll at the top,
	// so the caret tick sits well below the scrollbar thumb.
	off := 100 * len("line\n")
	st.Select(off, off)
	st.SetScrollY(0)
	tt.Frame()

	readLowerBar := func() []uint8 {
		img := tt.Image()
		b := img.Bounds()
		s := float32(b.Dx()) / 600
		x := int((600 - float32(scrollbarWidth)/2) * s)
		y0 := b.Dy() / 3
		out := make([]uint8, 0, (b.Dy()-y0)*4)
		for y := y0; y < b.Dy(); y++ {
			c := img.RGBAAt(x, y)
			out = append(out, c.R, c.G, c.B, c.A)
		}
		return out
	}

	withMarker := readLowerBar()
	st.HideCaretMarker = true
	tt.Frame()
	withoutMarker := readLowerBar()
	if slices.Equal(withMarker, withoutMarker) {
		t.Fatal("HideCaretMarker=true produced the same scrollbar pixels as default")
	}

	// Verify DiffState wires HideCaretMarker to its side editors as well.
	d := &DiffState{
		Old:             NewBuffer(strings.Repeat("line\n", 200)),
		New:             NewBuffer(strings.Repeat("line\n", 200)),
		Editable:        true,
		KeepScrollbars:  true,
		HideCaretMarker: true,
	}
	dt := ui.NewTester(func(c *ui.Context) {
		DiffView(c, d).Fill()
	}, 800, 400)
	dt.Frame()
	if !d.eds[0].o.hideCaretMarker || !d.eds[1].o.hideCaretMarker {
		t.Fatalf("DiffState.HideCaretMarker not wired to sides: old=%v new=%v",
			d.eds[0].o.hideCaretMarker, d.eds[1].o.hideCaretMarker)
	}
}
