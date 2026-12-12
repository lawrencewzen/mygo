package markdown

import (
	"reflect"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown/parser"
)

func TestRevealMaxFPSPacing(t *testing.T) {
	src := "Hello streaming world with enough words to pace across frames."
	o := &Options{Reveal: &Reveal{Unit: ByWord, MaxFPS: 30, CatchUp: 200 * time.Millisecond}}
	var revealed bool
	tt := ui.NewTester(func(c *ui.Context) {
		el := Stream(c, src, o)
		revealed = Revealed(el)
	}, 400, 200)

	// Step forward in 34ms increments (> 1/30s) until revealed.
	for range 20 {
		if revealed {
			break
		}
		tt.Advance(34 * time.Millisecond)
		tt.Frame()
	}
	if !revealed {
		t.Fatal("Stream with Reveal.MaxFPS=30 did not finish revealing")
	}

	// New source text should render immediately on the next frame.
	src += " More!"
	tt.Frame()
	if revealed {
		t.Fatal("Stream should not be revealed immediately after appending new text")
	}
}

func TestSpanFadeRangeFastPathMatchesFallback(t *testing.T) {
	now := time.Now()
	rs := revealState{
		marks: []revealMark{
			{at: 10, t: now.Add(-200 * time.Millisecond)},
			{at: 25, t: now.Add(-100 * time.Millisecond)},
			{at: 40, t: now.Add(-20 * time.Millisecond)},
		},
		fade: 300 * time.Millisecond,
	}
	fade := rs.fadeAt(now, false, nil)
	fadeRange := rs.fadeRangeAt(now, false, nil)
	if fade == nil || fadeRange == nil {
		t.Fatal("expected non-nil fade and fadeRange")
	}

	src := "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	d := parser.New(parser.Default)
	d.Set(src)

	buildWith := func(useFastPath bool) []ui.Span {
		var calls int
		sb := spanBuilder{
			d:     d,
			th:    DefaultTheme(&ui.Theme{}),
			block: 1,
			fade: func(off int) float32 {
				calls++
				return fade(off)
			},
		}
		if useFastPath {
			sb.fadeRange = fadeRange
		}
		var p para
		// Exercise: before marks[0], inside marks[0..1], crossing boundary, and after last mark.
		sb.p = &p
		sb.add(src[0:8], 0, 8, true, spanStyle{}, -1)
		if useFastPath && calls != 0 {
			t.Fatalf("expected 0 sb.fade calls for pre-mark fast-path, got %d", calls)
		}
		sb.add(src[12:22], 12, 22, true, spanStyle{}, -1)
		sb.add(src[20:32], 20, 32, true, spanStyle{}, -1)
		sb.add(src[42:55], 42, 55, true, spanStyle{}, -1)
		return p.pieces[0].spans
	}

	got := buildWith(true)
	want := buildWith(false)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("fadeRange spans mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}
}

func TestThemeChangePreservesParsedDoc(t *testing.T) {
	th1 := &Theme{Link: ui.RGB(10, 20, 30)}
	th2 := &Theme{Link: ui.RGB(40, 50, 60)}
	o := &Options{Theme: th1}
	var st *viewState
	tt := ui.NewTester(func(c *ui.Context) {
		root := View(c, "# Heading\n\nA [link](https://example.com) here.", o)
		st = *ui.Local(root, stateKey{}, newState)
	}, 400, 200)

	doc1 := st.doc
	if doc1 == nil {
		t.Fatal("expected parsed document")
	}

	o.Theme = th2
	tt.Frame()
	if st.doc != doc1 {
		t.Fatal("changing Theme replaced st.doc instead of preserving parsed AST")
	}
}
