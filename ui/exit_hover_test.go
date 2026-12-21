package ui

import (
	"testing"
	"time"
)

// TestExitTransitionElementQueriesNoPanic verifies that exit-transition ghost
// closures querying Element.Hovered/Pressed/Focused/FocusVisible during paint
// do not panic with expired-handle diagnostics (both standalone and inside a
// RetainLayer) when handleChecks is enabled.
func TestExitTransitionElementQueriesNoPanic(t *testing.T) {
	for _, inRetained := range []bool{false, true} {
		name := "standalone"
		if inRetained {
			name = "retained"
		}
		t.Run(name, func(t *testing.T) {
			show := true
			rev := uint64(1)
			var hovered, pressed, focused, focusVis bool
			var tt *Tester
			var now *time.Time
			build := func(c *context) {
				ctx := makeContext(c)
				body := func(c *Context) {
					if show {
						wrap := Box(c.Key("exit-wrap")).Size(120, 40).Transition(ElementTransition{
							Exit:         &Motion{Opacity: 0, Y: 8},
							ExitDuration: 120 * time.Millisecond,
						})
						wrap.Children(func() {
							btn := Box(c.Key("exit-btn")).Fill().Focusable()
							btn.Draw(func(p *Painter, r Rect) {
								hovered = btn.Hovered()
								pressed = btn.Pressed()
								focused = btn.Focused()
								focusVis = btn.FocusVisible()
								p.Fill(r, RGB(40, 80, 160), 6)
							})
							btn.DrawOver(func(p *Painter, r Rect) {
								_ = btn.Hovered()
								_ = btn.Pressed()
							})
						})
					}
				}
				if inRetained {
					RetainLayer(ctx, "layer", LayerSpec{Rev: rev, W: 200, H: 120, OpaqueBG: RGB(255, 255, 255)}, body)
				} else {
					body(ctx)
				}
			}
			tt, now = clockTester(build, 240, 160)
			tt.rt.handleChecks = true

			// Initial frame builds and paints the live element.
			tt.Frame()

			// Hide the element so animateExits clones it and paints the ghost
			// across multiple frames using the previous pass's Element closures.
			show = false
			rev = 2
			tt.Frame()
			for range 4 {
				*now = now.Add(30 * time.Millisecond)
				tt.Frame()
			}
			if hovered || pressed || focused || focusVis {
				t.Fatalf("exiting ghost queries should return false, got hovered=%v pressed=%v focused=%v focusVis=%v",
					hovered, pressed, focused, focusVis)
			}
			// Advance past exit completion and verify normal settling.
			*now = now.Add(200 * time.Millisecond)
			tt.Frame()
			if len(tt.rt.trans) != 0 {
				t.Fatalf("expected exit transition to finish, still have %d entries", len(tt.rt.trans))
			}
		})
	}
}
