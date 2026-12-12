package text

import (
	"fmt"
	"testing"
)

func TestTransientLayoutsDoNotEvictStatic(t *testing.T) {
	s := newSystem()
	s.eng = &stubEngine{}

	const staticCount = 128
	staticParams := make([]Params, staticCount)
	for i := range staticCount {
		staticParams[i] = Params{Text: fmt.Sprintf("static-row-%d", i)}
		s.Layout(staticParams[i])
	}
	if len(s.layouts) != staticCount {
		t.Fatalf("len(s.layouts) = %d, want %d", len(s.layouts), staticCount)
	}
	madeBefore := s.LayoutsMade()

	// Flood with transient growing prefixes well past maxTransientLayouts and maxLayouts.
	for i := range maxLayouts + 500 {
		p := Params{
			Text:      fmt.Sprintf("streaming prefix %d", i),
			Width:     200,
			Transient: true,
		}
		l := s.LayoutFrom(nil, p)
		if l == nil || len(l.Lines) == 0 {
			t.Fatalf("transient LayoutFrom returned empty layout at %d", i)
		}
	}

	if len(s.layouts) != staticCount {
		t.Fatalf("len(s.layouts) = %d after transient flood, want %d", len(s.layouts), staticCount)
	}
	if len(s.transientLayouts) > maxTransientLayouts {
		t.Fatalf("len(s.transientLayouts) = %d, want <= %d", len(s.transientLayouts), maxTransientLayouts)
	}

	// Verify none of the static entries were evicted.
	for i, p := range staticParams {
		if _, ok := s.layouts[p]; !ok {
			t.Fatalf("static layout %d was evicted by transient layouts", i)
		}
	}
	madeBeforeRequery := s.LayoutsMade()
	for _, p := range staticParams {
		s.Layout(p)
	}
	if got := s.LayoutsMade() - madeBeforeRequery; got != 0 {
		t.Fatalf("re-querying static layouts shaped %d times, want 0", got)
	}
	_ = madeBefore
}

func TestTransientLayoutMeasurementsMatchStatic(t *testing.T) {
	s := newSystem()
	s.eng = &stubEngine{}

	base := Params{Text: "hello streaming world", Width: 120}
	staticL := s.Layout(base)

	tr := base
	tr.Transient = true
	// Simulate two-pass measurement: Width=0 then Width=120 via LayoutFrom.
	tr0 := tr
	tr0.Width = 0
	l0 := s.Layout(tr0)
	trL := s.LayoutFrom(l0, tr)

	if trL.Width != staticL.Width || trL.Height != staticL.Height || len(trL.Lines) != len(staticL.Lines) {
		t.Fatalf("transient layout (%v x %v, %d lines) != static (%v x %v, %d lines)",
			trL.Width, trL.Height, len(trL.Lines), staticL.Width, staticL.Height, len(staticL.Lines))
	}
}
