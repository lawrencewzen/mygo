package windows

import (
	"testing"

	"github.com/egoist/mygo/internal/platform"
)

func samplePlacement(x, y, w, h float64) platform.WebViewPlacement {
	r := platform.RectF{X: x, Y: y, W: w, H: h}
	return platform.WebViewPlacement{
		Frame:   r,
		Clip:    r,
		Opacity: 1,
	}
}

func TestWebViewCommitStateSteadyZeroDirty(t *testing.T) {
	var st webViewCommitState
	in := webViewCommitInput{
		Placement: samplePlacement(100, 50, 400, 300),
		Shown:     true,
		DPI:       96,
		ZOrder:    0,
		HasCtl:    true,
	}
	flags, g := st.diff(in)
	if !flags.hasDComp() || flags&dirtyBounds == 0 || flags&dirtyVisible == 0 {
		t.Fatalf("first shown diff missing expected flags: %v", flags)
	}
	st.commit(in, g)

	// Identical next frame: zero COM IPC, zero DComp commit.
	flags, _ = st.diff(in)
	if flags != 0 {
		t.Fatalf("steady-state diff = %v, want 0", flags)
	}

	// Covers-only change is not part of commit state: zero COM IPC, zero DComp commit.
	inCovers := in
	inCovers.Placement.Covers = []platform.RectF{{X: 110, Y: 60, W: 50, H: 20}}
	flags, _ = st.diff(inCovers)
	if flags != 0 {
		t.Fatalf("covers-only diff = %v, want 0", flags)
	}
}

func TestWebViewCommitStateHiddenSkipAndReShow(t *testing.T) {
	var st webViewCommitState

	// Never-shown WebView before controller exists: only mark valid, zero DComp.
	inHiddenNoCtl := webViewCommitInput{Shown: false, DPI: 96, ZOrder: -1, HasCtl: false}
	flags, g := st.diff(inHiddenNoCtl)
	if flags.hasDComp() || flags&(dirtyBounds|dirtyVisible) != 0 {
		t.Fatalf("never-shown no-ctl diff = %v, want 0 visual/ctl flags", flags)
	}
	st.commit(inHiddenNoCtl, g)
	if !st.canSkipHiddenPlace(false, false) {
		t.Fatal("expected never-shown hidden WebView to be skippable")
	}

	// Controller becomes ready while still hidden: emit dirtyVisible once so it stays hidden.
	if st.canSkipHiddenPlace(false, true) {
		t.Fatal("expected controller-ready hidden WebView NOT to be skippable")
	}
	inHiddenCtl := webViewCommitInput{Shown: false, DPI: 96, ZOrder: -1, HasCtl: true}
	flags, g = st.diff(inHiddenCtl)
	if flags&dirtyVisible == 0 || flags.hasDComp() || flags&dirtyBounds != 0 {
		t.Fatalf("hidden ctl-ready diff = %v, want only dirtyVisible", flags)
	}
	st.commit(inHiddenCtl, g)
	if !st.canSkipHiddenPlace(false, true) {
		t.Fatal("expected hidden WebView with unchanged ctl to be skippable")
	}

	// Show WebView at rect A.
	inShownA := webViewCommitInput{
		Placement: samplePlacement(10, 20, 300, 200),
		Shown:     true,
		DPI:       96,
		ZOrder:    0,
		HasCtl:    true,
	}
	flags, g = st.diff(inShownA)
	if !flags.hasDComp() || flags&dirtyBounds == 0 || flags&dirtyVisible == 0 {
		t.Fatalf("first show diff = %v, want full flags", flags)
	}
	st.commit(inShownA, g)

	// Hide WebView: only dirtyVisible + dirtyZOrder, zero DComp visual calls.
	inHide := inHiddenCtl
	flags, g = st.diff(inHide)
	if flags.hasDComp() || flags&dirtyBounds != 0 || flags&dirtyVisible == 0 {
		t.Fatalf("hide diff = %v, want only dirtyVisible(+zorder)", flags)
	}
	st.commit(inHide, g)

	// Stay hidden: zero flags, skippable.
	flags, _ = st.diff(inHide)
	if flags != 0 || !st.canSkipHiddenPlace(false, true) {
		t.Fatalf("repeated hidden diff = %v, want 0 and skippable", flags)
	}

	// Re-show at the EXACT same rect: preserve geometry -> zero DComp visual or bounds calls!
	flags, g = st.diff(inShownA)
	if flags.hasDComp() || flags&dirtyBounds != 0 || flags&dirtyVisible == 0 {
		t.Fatalf("re-show same rect diff = %v, want only dirtyVisible(+zorder)", flags)
	}
	st.commit(inShownA, g)

	// Hide again, then re-show at a moved rect: must dirty geometry + bounds + visible.
	flags, g = st.diff(inHide)
	st.commit(inHide, g)
	inShownB := inShownA
	inShownB.Placement = samplePlacement(40, 20, 300, 200)
	flags, _ = st.diff(inShownB)
	if flags&dirtyClipVisual == 0 || flags&dirtyBounds == 0 || flags&dirtyVisible == 0 {
		t.Fatalf("re-show moved rect diff = %v, want clip+bounds+visible", flags)
	}
}

func TestWebViewCommitStateGranularFields(t *testing.T) {
	var st webViewCommitState
	base := webViewCommitInput{
		Placement: samplePlacement(10, 20, 300, 200),
		Shown:     true,
		DPI:       96,
		ZOrder:    0,
		HasCtl:    true,
	}
	_, g := st.diff(base)
	st.commit(base, g)

	// Opacity change only.
	op := base
	op.Placement.Opacity = 0.5
	flags, _ := st.diff(op)
	if flags != dirtyOpacity {
		t.Fatalf("opacity diff = %v, want dirtyOpacity only", flags)
	}

	// Radii change only.
	rad := base
	rad.Placement.Radii = [4]float64{8, 8, 8, 8}
	flags, _ = st.diff(rad)
	if flags != dirtyCorners {
		t.Fatalf("radii diff = %v, want dirtyCorners only", flags)
	}

	// DPI change updates geometry + bounds, not visible.
	dpi := base
	dpi.DPI = 144
	flags, _ = st.diff(dpi)
	if !flags.hasDComp() || flags&dirtyBounds == 0 || flags&dirtyVisible != 0 {
		t.Fatalf("dpi diff = %v, want dcomp+bounds without visible", flags)
	}

	// Host hidden toggles only dirtyVisible.
	hh := base
	hh.HostHidden = true
	flags, _ = st.diff(hh)
	if flags != dirtyVisible {
		t.Fatalf("hostHidden diff = %v, want dirtyVisible only", flags)
	}

	// Z-order change alone does not trigger DComp property updates or bounds.
	zo := base
	zo.ZOrder = 2
	flags, _ = st.diff(zo)
	if flags != dirtyZOrder || flags.hasDComp() {
		t.Fatalf("zorder diff = %v, want dirtyZOrder only", flags)
	}

	// Controller created after geometry commit emits bounds + visible without redoing DComp visuals.
	var stNoCtl webViewCommitState
	noCtl := base
	noCtl.HasCtl = false
	_, g2 := stNoCtl.diff(noCtl)
	stNoCtl.commit(noCtl, g2)
	flags, _ = stNoCtl.diff(base)
	if flags.hasDComp() || flags&dirtyBounds == 0 || flags&dirtyVisible == 0 {
		t.Fatalf("controller-ready after geometry diff = %v, want bounds+visible only", flags)
	}

	// Regression (P0-2): shown before controller ready -> hidden -> controller
	// ready while hidden -> re-shown at same rect MUST still emit dirtyBounds.
	var stHiddenReady webViewCommitState
	_, g3 := stHiddenReady.diff(noCtl)
	stHiddenReady.commit(noCtl, g3)
	hideNoCtl := webViewCommitInput{Shown: false, DPI: 96, ZOrder: -1, HasCtl: false}
	_, g4 := stHiddenReady.diff(hideNoCtl)
	stHiddenReady.commit(hideNoCtl, g4)
	hideWithCtl := webViewCommitInput{Shown: false, DPI: 96, ZOrder: -1, HasCtl: true}
	_, g5 := stHiddenReady.diff(hideWithCtl)
	stHiddenReady.commit(hideWithCtl, g5)
	if stHiddenReady.BoundsValid {
		t.Fatal("BoundsValid must remain false until putBounds actually runs while shown")
	}
	flags, g6 := stHiddenReady.diff(base)
	if flags&dirtyBounds == 0 || flags&dirtyVisible == 0 {
		t.Fatalf("re-show after hidden controller-ready diff = %v, want bounds+visible", flags)
	}
	stHiddenReady.commit(base, g6)
	if !stHiddenReady.BoundsValid {
		t.Fatal("expected BoundsValid=true after shown commit with controller")
	}

	// Regression (P0-1): translating Frame and Clip together keeps webX/webY
	// unchanged (0,0) but MUST return the updated g.pageAt for hit testing.
	moved := base
	moved.Placement = samplePlacement(150, 80, 300, 200)
	flags, gm := stHiddenReady.diff(moved)
	if flags&dirtyWebVisual != 0 {
		t.Fatalf("expected dirtyWebVisual=0 on equal Frame/Clip shift, got %v", flags)
	}
	if gm.pageAt != [2]float32{150, 80} {
		t.Fatalf("translated g.pageAt = %v, want [150 80]", gm.pageAt)
	}
}

func TestWebViewSuspendStateMachine(t *testing.T) {
	var s webViewSuspendState

	// Suspend while visible defers instead of calling TrySuspend.
	if call, _ := s.beginSuspend(true, true); call {
		t.Fatal("must not call TrySuspend while visible")
	}
	if !s.shouldDeferredSuspend(false, true) {
		t.Fatal("expected deferred suspend once hidden")
	}

	// Begin actual suspend while hidden.
	call, gen1 := s.beginSuspend(false, true)
	if !call {
		t.Fatal("expected TrySuspend call while hidden")
	}
	// Duplicate suspend while in-flight is a no-op.
	if call2, _ := s.beginSuspend(false, true); call2 {
		t.Fatal("must not overlap two TrySuspend calls")
	}

	// Resume cancels in-flight suspend and calls Resume.
	if !s.beginResume(true) {
		t.Fatal("expected Resume call when cancelling in-flight suspend")
	}
	// Stale completion callback for gen1 must be ignored.
	s.finishSuspend(gen1, true)
	if s.suspended || s.wantSuspend || s.inFlight {
		t.Fatalf("stale callback corrupted state: %+v", s)
	}

	// Suspend completes cleanly while hidden.
	call, gen2 := s.beginSuspend(false, true)
	if !call {
		t.Fatal("expected TrySuspend call")
	}
	s.finishSuspend(gen2, true)
	if !s.suspended || !s.shouldAutoResume() {
		t.Fatalf("expected suspended state, got %+v", s)
	}

	// Resume clears suspended state.
	if !s.beginResume(true) {
		t.Fatal("expected Resume call")
	}
	if s.beginResume(true) {
		t.Fatal("second Resume should be a no-op")
	}

	// Suspend before webview exists defers until ready.
	if call, _ := s.beginSuspend(false, false); call {
		t.Fatal("must not call TrySuspend before webview exists")
	}
	if !s.shouldDeferredSuspend(false, true) {
		t.Fatal("expected deferred suspend once webview exists and is hidden")
	}

	// Regression (P1-5B): once TrySuspend is dispatched and fails, wantSuspend
	// is cleared so PlaceWebViews does not retry infinitely.
	call, gen3 := s.beginSuspend(false, true)
	if !call {
		t.Fatal("expected deferred TrySuspend dispatch")
	}
	s.finishSuspend(gen3, false)
	if s.suspended || s.inFlight || s.shouldDeferredSuspend(false, true) {
		t.Fatalf("failed TrySuspend must not leave deferred retry armed: %+v", s)
	}
}
