package ui

import (
	"github.com/egoist/mygo/internal/platform"
	"github.com/egoist/mygo/internal/scene"
)

type noPresentHost struct{ *headless }

func (noPresentHost) present(*scene.Scene) {}

// SetNoPresent disables software rasterization in headless.present so
// benchmarks can measure pure UI + scene generation cost (D3D11/Metal-equivalent).
func (t *Tester) SetNoPresent() { t.rt.host = noPresentHost{t.h} }

// HostMove moves the pointer to (x, y) as a window's surface does: the
// frame the move asks for, if any, comes as the surface's next, which
// paints the last frame's elements again when that is all it needs, where
// Move builds a frame anew whatever the move asked for.
func (t *Tester) HostMove(x, y float32) {
	t.hostEvent(platform.SurfaceEvent{Kind: platform.PointerMove, X: float64(x), Y: float64(y)})
}

// HostScroll sends a precise PointerScroll event through surfaceFrame.
func (t *Tester) HostScroll(x, y, dx, dy float32) {
	t.hostEvent(platform.SurfaceEvent{Kind: platform.PointerScroll, X: float64(x), Y: float64(y), DX: float64(dx), DY: float64(dy), Precise: true})
}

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
