package ui

import (
	"slices"
	"testing"
	"time"
)

// aimMenuApp is a row filling the window whose menu, drawn in the window,
// has a submenu taller than the items below the one opening it.
type aimMenuApp struct{}

func (a *aimMenuApp) view(c *context) {
	coreColumn(c).Fill().Padding(20).Children(func() {
		row := coreRow(c).FillWidth().Padding(8).Children(func() { coreText(c, "Report.pdf") })
		row.PopoverMenu(func(m *Menu) {
			m.Item("Open")
			m.Submenu("Move to", func(m *Menu) {
				for _, f := range []string{"Desktop", "Documents", "Downloads", "Music", "Pictures"} {
					m.Item(f)
				}
			})
			m.Item("Copy")
			m.Item("Rename")
		})
	})
}

// menuHighlights returns the labels of the items highlighted in the drawn
// menu, of the menu and of each submenu that shows.
func menuHighlights(tt *Tester) []string {
	d := tt.rt.menu.drawn
	if d == nil {
		return nil
	}
	var labels []string
	for _, ref := range d.highlighted {
		labels = append(labels, ref.label)
	}
	return labels
}

// menuLevelBox returns the box of the panel of the drawn menu at level, 0
// for the menu and 1 for its submenu.
func menuLevelBox(t *testing.T, tt *Tester, level int) Rect {
	t.Helper()
	d := tt.rt.menu.drawn
	if d == nil || level >= len(d.menu.levels) {
		t.Fatalf("no panel at level %d", level)
	}
	st := tt.rt.states[d.menu.levels[level].panel]
	if st == nil {
		t.Fatalf("the panel at level %d was not built", level)
	}
	return transformRect(st.world, Rect{st.x, st.y, st.w, st.h})
}

// textCenter returns the middle of the text s, which the test fails without.
func textCenter(t *testing.T, tt *Tester, s string) (x, y float32) {
	t.Helper()
	r, ok := tt.Find(s)
	if !ok {
		t.Fatalf("no %q: %q", s, tt.Texts())
	}
	return r.X + r.W/2, r.Y + r.H/2
}

// openMoveTo opens the menu anew with a right-click at (x, y), and the
// submenu of Move to with the pointer at the middle of its row, from where
// it heads on.
func openMoveTo(t *testing.T, tt *Tester, x, y float32) (px, py float32) {
	t.Helper()
	for i := 0; i < 3 && menuShows(tt); i++ {
		tt.Key(0, KeyEscape)
	}
	tt.RightClickAt(x, y)
	_, my := textCenter(t, tt, "Move to")
	box := menuLevelBox(t, tt, 0)
	px, py = box.X+box.W/2, my
	tt.Move(px, py)
	if !tt.HasText("Desktop") || !slices.Equal(menuHighlights(tt), []string{"Move to"}) {
		t.Fatalf("the submenu did not open on Move to: highlighted %q", menuHighlights(tt))
	}
	return px, py
}

// TestPopoverMenuAimsAtSubmenu checks the pointer moving across the items
// of a menu toward the submenu open from it keeps the submenu, and the
// highlight where it is, until it rests on an item (#1916).
func TestPopoverMenuAimsAtSubmenu(t *testing.T) {
	a := &aimMenuApp{}
	tt := coreNewTester(a.view, 600, 400)
	_, ry := textCenter(t, tt, "Report.pdf")
	openMoveTo(t, tt, 40, ry)
	box, sub := menuLevelBox(t, tt, 0), menuLevelBox(t, tt, 1)
	if sub.X < box.X+box.W/2 {
		t.Fatalf("the submenu at %+v does not open after the menu at %+v", sub, box)
	}

	// Down and across onto Copy, toward the submenu: Copy takes no highlight.
	_, cy := textCenter(t, tt, "Copy")
	cx := box.X + box.W - 10
	tt.Move(cx, cy)
	if !tt.HasText("Desktop") || !slices.Equal(menuHighlights(tt), []string{"Move to"}) {
		t.Fatalf("crossing Copy toward the submenu: submenu shows %v, highlighted %q", tt.HasText("Desktop"), menuHighlights(tt))
	}
	// Resting there, Copy takes it once the grace ends, and the submenu closes.
	tt.Advance(menuAimGrace - time.Millisecond)
	if !tt.HasText("Desktop") || !slices.Equal(menuHighlights(tt), []string{"Move to"}) {
		t.Fatalf("before the grace ends: submenu shows %v, highlighted %q", tt.HasText("Desktop"), menuHighlights(tt))
	}
	tt.Advance(2 * time.Millisecond)
	if tt.HasText("Desktop") || !slices.Equal(menuHighlights(tt), []string{"Copy"}) {
		t.Fatalf("resting on Copy past the grace: submenu shows %v, highlighted %q", tt.HasText("Desktop"), menuHighlights(tt))
	}

	// Moving on toward it, the grace starts over, and the pointer reaches it.
	px, _ := openMoveTo(t, tt, 40, ry)
	tt.Move(px+(cx-px)/2, cy-2) // onto Copy
	tt.Advance(menuAimGrace / 2)
	tt.Move(cx, cy)
	tt.Advance(menuAimGrace * 3 / 4)
	if !tt.HasText("Desktop") || !slices.Equal(menuHighlights(tt), []string{"Move to"}) {
		t.Fatalf("moving on toward the submenu: submenu shows %v, highlighted %q", tt.HasText("Desktop"), menuHighlights(tt))
	}
	tt.Move(textCenter(t, tt, "Documents"))
	if !slices.Equal(menuHighlights(tt), []string{"Move to", "Documents"}) {
		t.Fatalf("reaching the submenu: highlighted %q", menuHighlights(tt))
	}
	tt.Advance(time.Second)
	if !tt.HasText("Desktop") || !slices.Equal(menuHighlights(tt), []string{"Move to", "Documents"}) {
		t.Fatalf("resting in the submenu: submenu shows %v, highlighted %q", tt.HasText("Desktop"), menuHighlights(tt))
	}

	// Moving away from the submenu, the item under the pointer takes the
	// highlight at once.
	openMoveTo(t, tt, 40, ry)
	tt.Move(box.X+10, cy)
	if tt.HasText("Desktop") || !slices.Equal(menuHighlights(tt), []string{"Copy"}) {
		t.Fatalf("moving away from the submenu: submenu shows %v, highlighted %q", tt.HasText("Desktop"), menuHighlights(tt))
	}
	// As it does moving straight down, outside the triangle.
	px, _ = openMoveTo(t, tt, 40, ry)
	_, rny := textCenter(t, tt, "Rename")
	tt.Move(px+4, rny)
	if tt.HasText("Desktop") || !slices.Equal(menuHighlights(tt), []string{"Rename"}) {
		t.Fatalf("moving down to Rename: submenu shows %v, highlighted %q", tt.HasText("Desktop"), menuHighlights(tt))
	}

	// The keys move the highlight at once, as ever.
	openMoveTo(t, tt, 40, ry)
	tt.Key(0, KeyDown)
	if tt.HasText("Desktop") || !slices.Equal(menuHighlights(tt), []string{"Copy"}) {
		t.Fatalf("Down with the submenu open: submenu shows %v, highlighted %q", tt.HasText("Desktop"), menuHighlights(tt))
	}
}

// TestPopoverMenuAimsAtSubmenuOnTheLeft checks a submenu that opens before
// its menu, where the window has no room after it, keeps open as the
// pointer heads left for it.
func TestPopoverMenuAimsAtSubmenuOnTheLeft(t *testing.T) {
	a := &aimMenuApp{}
	tt := coreNewTester(a.view, 600, 400)
	_, ry := textCenter(t, tt, "Report.pdf")
	openMoveTo(t, tt, 570, ry)
	box, sub := menuLevelBox(t, tt, 0), menuLevelBox(t, tt, 1)
	if sub.X+sub.W > box.X+box.W/2 {
		t.Fatalf("the submenu at %+v does not open before the menu at %+v", sub, box)
	}

	_, cy := textCenter(t, tt, "Copy")
	tt.Move(box.X+10, cy)
	if !tt.HasText("Desktop") || !slices.Equal(menuHighlights(tt), []string{"Move to"}) {
		t.Fatalf("crossing Copy toward the submenu: submenu shows %v, highlighted %q", tt.HasText("Desktop"), menuHighlights(tt))
	}
	tt.Advance(menuAimGrace + time.Millisecond)
	if tt.HasText("Desktop") || !slices.Equal(menuHighlights(tt), []string{"Copy"}) {
		t.Fatalf("resting on Copy past the grace: submenu shows %v, highlighted %q", tt.HasText("Desktop"), menuHighlights(tt))
	}

	// Heading right, away from it, Copy takes the highlight at once.
	openMoveTo(t, tt, 570, ry)
	tt.Move(box.X+box.W-10, cy)
	if tt.HasText("Desktop") || !slices.Equal(menuHighlights(tt), []string{"Copy"}) {
		t.Fatalf("moving away from the submenu: submenu shows %v, highlighted %q", tt.HasText("Desktop"), menuHighlights(tt))
	}
}

func approxEqual(a, b float32) bool {
	d := a - b
	return d >= -0.5 && d <= 0.5
}

// TestPopoverMenuSubmenuClearOfParent checks a submenu does not overlap its
// parent panel on either side (opening right, flipping left, RTL, or with
// custom panel padding), keeping a t.Space(1) gap outside the parent's border.
func TestPopoverMenuSubmenuClearOfParent(t *testing.T) {
	a := &aimMenuApp{}
	tt := coreNewTester(a.view, 600, 400)
	wantGap := tt.rt.theme.Space(1)
	_, ry := textCenter(t, tt, "Report.pdf")

	// Opening to the right (LTR).
	openMoveTo(t, tt, 40, ry)
	box, sub := menuLevelBox(t, tt, 0), menuLevelBox(t, tt, 1)
	if got := sub.X - (box.X + box.W); !approxEqual(got, wantGap) {
		t.Fatalf("right submenu gap = %.2f, want %.2f (parent=%+v sub=%+v)", got, wantGap, box, sub)
	}

	// Flipping to the left near the right edge (LTR).
	openMoveTo(t, tt, 570, ry)
	box, sub = menuLevelBox(t, tt, 0), menuLevelBox(t, tt, 1)
	if got := box.X - (sub.X + sub.W); !approxEqual(got, wantGap) {
		t.Fatalf("left-flipped submenu gap = %.2f, want %.2f (parent=%+v sub=%+v)", got, wantGap, box, sub)
	}

	// RTL: opens to the left by default, and flips right near the left edge.
	ttRTL := coreNewTester(a.view, 600, 400)
	ttRTL.SetDirection(RightToLeft)
	_, ry = textCenter(t, ttRTL, "Report.pdf")
	openMoveTo(t, ttRTL, 560, ry)
	box, sub = menuLevelBox(t, ttRTL, 0), menuLevelBox(t, ttRTL, 1)
	if got := box.X - (sub.X + sub.W); !approxEqual(got, wantGap) {
		t.Fatalf("RTL left submenu gap = %.2f, want %.2f (parent=%+v sub=%+v)", got, wantGap, box, sub)
	}

	openMoveTo(t, ttRTL, 30, ry)
	box, sub = menuLevelBox(t, ttRTL, 0), menuLevelBox(t, ttRTL, 1)
	if got := sub.X - (box.X + box.W); !approxEqual(got, wantGap) {
		t.Fatalf("RTL right-flipped submenu gap = %.2f, want %.2f (parent=%+v sub=%+v)", got, wantGap, box, sub)
	}

	// Custom panel padding and nested L3 submenu still clear their parent panels.
	ttCustom := coreNewTester(func(c *context) {
		coreColumn(c).Fill().Padding(20).Children(func() {
			corePopoverMenuButton(c, "Actions", func(m *Menu) {
				m.Submenu("L1", func(m *Menu) {
					m.Submenu("L2", func(m *Menu) {
						m.Item("Leaf")
					})
				})
			}, PopoverMenuButtonOptions{
				Panel: func(panel Element) {
					panel.Padding(6, 10)
				},
			})
		})
	}, 800, 400)
	ttCustom.Click("Actions")
	ttCustom.Key(0, KeyDown)
	ttCustom.Key(0, KeyRight)
	ttCustom.Key(0, KeyRight)
	if !ttCustom.HasText("Leaf") {
		t.Fatalf("nested L3 submenu did not open: %q", ttCustom.Texts())
	}
	l0, l1, l2 := menuLevelBox(t, ttCustom, 0), menuLevelBox(t, ttCustom, 1), menuLevelBox(t, ttCustom, 2)
	if got := l1.X - (l0.X + l0.W); !approxEqual(got, wantGap) {
		t.Fatalf("custom-padded L1->L2 gap = %.2f, want %.2f (l0=%+v l1=%+v)", got, wantGap, l0, l1)
	}
	if got := l2.X - (l1.X + l1.W); !approxEqual(got, wantGap) {
		t.Fatalf("custom-padded L2->L3 gap = %.2f, want %.2f (l1=%+v l2=%+v)", got, wantGap, l1, l2)
	}
}
