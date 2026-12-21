package ui

// HoverScrolledOnly runs engine.hoverScrolled directly for microbenchmarking.
func (t *Tester) HoverScrolledOnly() { t.rt.hoverScrolled() }

// ScrollDeltaForBench marks a list state as scrolled by dy without rebuilding,
// for microbenchmarking HoverScrolledOnly.
func (t *Tester) ScrollStateDelta(s *ListState, dy float64) {
	if s.frame.e != nil && s.frame.e.st != nil {
		s.frame.e.st.scrollY += dy
	}
}

// Paints returns how many times the Tester's window painted.
func (t *Tester) Paints() int { return int(t.rt.paints) }
