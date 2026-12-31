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

func (t *Tester) dispatchHostEvent(ev platform.SurfaceEvent) {
	t.h.requested.Store(false)
	t.rt.event(ev)
	for i := 0; i < 20 && t.asked(); i++ {
		t.h.requested.Store(false)
		t.runLater()
		t.rt.surfaceFrame()
	}
}

// HostMove moves the pointer to (x, y) as a window's surface does: the
// frame the move asks for, if any, comes as the surface's next, which
// paints the last frame's elements again when that is all it needs, where
// Move builds a frame anew whatever the move asked for.
func (t *Tester) HostMove(x, y float32) {
	t.dispatchHostEvent(platform.SurfaceEvent{Kind: platform.PointerMove, X: float64(x), Y: float64(y)})
}

// HostScroll sends a precise PointerScroll event through surfaceFrame.
func (t *Tester) HostScroll(x, y, dx, dy float32) {
	t.dispatchHostEvent(platform.SurfaceEvent{Kind: platform.PointerScroll, X: float64(x), Y: float64(y), DX: float64(dx), DY: float64(dy), Precise: true})
}

// HostScrollPhase sends a precise PointerScroll event with explicit trackpad
// scroll and momentum phases without draining future bounce frames.
func (t *Tester) HostScrollPhase(x, y, dx, dy float32, phase, momentumPhase ScrollPhase) {
	t.rt.event(platform.SurfaceEvent{
		Kind:          platform.PointerScroll,
		X:             float64(x),
		Y:             float64(y),
		DX:            float64(dx),
		DY:            float64(dy),
		Precise:       true,
		Momentum:      momentumPhase != ScrollPhaseNone,
		ScrollPhase:   platform.ScrollPhase(phase),
		MomentumPhase: platform.ScrollPhase(momentumPhase),
	})
	if t.asked() {
		t.h.requested.Store(false)
		t.runLater()
		t.rt.surfaceFrame()
		t.frameAt = t.now
	}
}
