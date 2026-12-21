package windows

// This file has no build constraint: mouse message coalescing logic is pure
// arithmetic over message headers, tested on every platform.

const (
	winWMMouseMove   = 0x0200
	winWMMouseWheel  = 0x020A
	winWMMouseHWheel = 0x020E
	winMKControl     = 0x0008
	maxMouseCoalesce = 64
)

// mouseMsgInfo is the subset of Win32 MSG inspected when coalescing redundant
// high-frequency mouse messages.
type mouseMsgInfo struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
}

func isCoalescableMouseMessage(m uint32) bool {
	return m == winWMMouseMove || m == winWMMouseWheel || m == winWMMouseHWheel
}

// coalesceMousePair merges next into cur when next is a consecutive redundant
// mouse message targeting the same HWND and modifier state.
//
//   - WM_MOUSEMOVE: keeps the newest position and timestamp when WParam
//     (buttons/modifiers) matches.
//   - WM_MOUSEWHEEL / WM_MOUSEHWHEEL: sums int16 deltas when LOWORD(WParam)
//     and screen position (LParam) match, without overflowing int16. Ctrl+wheel
//     messages are never coalesced so touchpad pinch detection
//     (delta%120 != 0 && MK_CONTROL) stays exact.
func coalesceMousePair(cur, next mouseMsgInfo) (mouseMsgInfo, bool) {
	if cur.HWnd != next.HWnd || cur.Message != next.Message {
		return cur, false
	}
	switch cur.Message {
	case winWMMouseMove:
		if cur.WParam != next.WParam {
			return cur, false
		}
		return next, true
	case winWMMouseWheel, winWMMouseHWheel:
		keys := uint16(cur.WParam)
		if keys != uint16(next.WParam) || cur.LParam != next.LParam {
			return cur, false
		}
		if cur.Message == winWMMouseWheel && keys&winMKControl != 0 {
			return cur, false
		}
		d1 := int32(int16(cur.WParam >> 16))
		d2 := int32(int16(next.WParam >> 16))
		p1 := d1%120 != 0
		p2 := d2%120 != 0
		sum := d1 + d2
		if p1 != p2 || sum == 0 || (p1 && sum%120 == 0) || sum < -32768 || sum > 32767 {
			return cur, false
		}
		merged := next
		merged.WParam = uintptr(keys) | uintptr(uint16(int16(sum)))<<16
		return merged, true
	default:
		return cur, false
	}
}
