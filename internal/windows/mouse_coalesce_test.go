package windows

import "testing"

func packWheel(delta int16, keys uint16) uintptr {
	return uintptr(keys) | uintptr(uint16(delta))<<16
}

func TestCoalesceMouseMove(t *testing.T) {
	a := mouseMsgInfo{HWnd: 1, Message: winWMMouseMove, WParam: 0, LParam: 0x0010_0020, Time: 10}
	b := mouseMsgInfo{HWnd: 1, Message: winWMMouseMove, WParam: 0, LParam: 0x0030_0040, Time: 12}

	merged, ok := coalesceMousePair(a, b)
	if !ok || merged != b {
		t.Fatalf("coalesceMousePair move = (%+v, %v), want (%+v, true)", merged, ok, b)
	}

	// Different HWND must not coalesce.
	if _, ok := coalesceMousePair(a, mouseMsgInfo{HWnd: 2, Message: winWMMouseMove, WParam: 0, LParam: 0x0030_0040}); ok {
		t.Fatal("must not coalesce across different HWNDs")
	}
	// Different button/modifier state must not coalesce.
	if _, ok := coalesceMousePair(a, mouseMsgInfo{HWnd: 1, Message: winWMMouseMove, WParam: 1, LParam: 0x0030_0040}); ok {
		t.Fatal("must not coalesce when WParam differs")
	}
	// Non-mouse message must not coalesce.
	if _, ok := coalesceMousePair(a, mouseMsgInfo{HWnd: 1, Message: 0x0201}); ok {
		t.Fatal("must not coalesce across different message kinds")
	}
}

func TestCoalesceMouseWheel(t *testing.T) {
	a := mouseMsgInfo{HWnd: 1, Message: winWMMouseWheel, WParam: packWheel(120, 0), LParam: 0x0064_00C8, Time: 10}
	b := mouseMsgInfo{HWnd: 1, Message: winWMMouseWheel, WParam: packWheel(120, 0), LParam: 0x0064_00C8, Time: 15}

	merged, ok := coalesceMousePair(a, b)
	if !ok {
		t.Fatal("expected wheel messages to coalesce")
	}
	if got := int16(merged.WParam >> 16); got != 240 || merged.Time != 15 {
		t.Fatalf("merged wheel delta=%d time=%d, want 240, 15", got, merged.Time)
	}

	// Horizontal wheel coalesces too, including negative deltas.
	ha := mouseMsgInfo{HWnd: 1, Message: winWMMouseHWheel, WParam: packWheel(-60, 0), LParam: 0x0064_00C8, Time: 1}
	hb := mouseMsgInfo{HWnd: 1, Message: winWMMouseHWheel, WParam: packWheel(-40, 0), LParam: 0x0064_00C8, Time: 2}
	hm, ok := coalesceMousePair(ha, hb)
	if !ok || int16(hm.WParam>>16) != -100 {
		t.Fatalf("merged hwheel = (%d, %v), want (-100, true)", int16(hm.WParam>>16), ok)
	}

	// Different screen coordinates must not coalesce.
	diffPos := b
	diffPos.LParam = 0x0065_00C8
	if _, ok := coalesceMousePair(a, diffPos); ok {
		t.Fatal("must not coalesce wheel messages at different screen positions")
	}

	// Different keys must not coalesce.
	diffKeys := b
	diffKeys.WParam = packWheel(120, 0x0004) // MK_SHIFT
	if _, ok := coalesceMousePair(a, diffKeys); ok {
		t.Fatal("must not coalesce wheel messages with different modifiers")
	}

	// Ctrl+wheel (potential touchpad pinch) must never coalesce.
	ca := a
	cb := b
	ca.WParam = packWheel(40, winMKControl)
	cb.WParam = packWheel(80, winMKControl)
	if _, ok := coalesceMousePair(ca, cb); ok {
		t.Fatal("must not coalesce Ctrl+wheel (pinch detection)")
	}

	// Overflow guard for int16 delta.
	oa := a
	ob := b
	oa.WParam = packWheel(30000, 0)
	ob.WParam = packWheel(5000, 0)
	if _, ok := coalesceMousePair(oa, ob); ok {
		t.Fatal("must not overflow int16 wheel delta")
	}

	// Regression (P1-6): preserve precise touchpad classification (delta%120 != 0).
	p1 := mouseMsgInfo{HWnd: 1, Message: winWMMouseWheel, WParam: packWheel(40, 0), LParam: 0x0064_00C8}
	p2 := mouseMsgInfo{HWnd: 1, Message: winWMMouseWheel, WParam: packWheel(40, 0), LParam: 0x0064_00C8}
	if pm, ok := coalesceMousePair(p1, p2); !ok || int16(pm.WParam>>16) != 80 {
		t.Fatalf("expected two +40 precise deltas to coalesce to 80, got (%d, %v)", int16(pm.WParam>>16), ok)
	}
	// Precise deltas summing to a multiple of 120 must NOT coalesce.
	p60a := mouseMsgInfo{HWnd: 1, Message: winWMMouseWheel, WParam: packWheel(60, 0), LParam: 0x0064_00C8}
	p60b := mouseMsgInfo{HWnd: 1, Message: winWMMouseWheel, WParam: packWheel(60, 0), LParam: 0x0064_00C8}
	if _, ok := coalesceMousePair(p60a, p60b); ok {
		t.Fatal("must not coalesce precise deltas summing to 120")
	}
	// Mixed precise + discrete deltas must NOT coalesce.
	if _, ok := coalesceMousePair(p60a, a); ok {
		t.Fatal("must not coalesce precise and discrete deltas")
	}
	// Canceling deltas summing to 0 must NOT coalesce.
	neg120 := mouseMsgInfo{HWnd: 1, Message: winWMMouseWheel, WParam: packWheel(-120, 0), LParam: 0x0064_00C8}
	if _, ok := coalesceMousePair(a, neg120); ok {
		t.Fatal("must not coalesce deltas summing to 0")
	}
}
