//go:build windows

package d3d11

import "testing"

func TestDXGIOcclusionState(t *testing.T) {
	orig := presentCall
	defer func() { presentCall = orig }()

	var ret uintptr = dxgiStatusOccluded
	presentCall = func(sc, sync, flags uintptr, params *presentParameters) uintptr {
		return ret
	}

	r := &Renderer{swapChain: 1, ctx1: 1}
	if err := r.show(0); err != nil {
		t.Fatalf("show failed: %v", err)
	}
	if !r.Occluded() {
		t.Fatalf("expected Occluded() == true after DXGI_STATUS_OCCLUDED")
	}
	if r.held {
		t.Fatalf("expected held == false after DXGI_STATUS_OCCLUDED")
	}
	if !r.TestOccluded() {
		t.Fatalf("expected TestOccluded() == true while still occluded")
	}

	ret = 0 // S_OK
	if r.TestOccluded() {
		t.Fatalf("expected TestOccluded() == false after S_OK")
	}
	if r.Occluded() {
		t.Fatalf("expected Occluded() == false after TestOccluded S_OK")
	}

	ret = dxgiStatusOccluded
	if err := r.show(0); err != nil {
		t.Fatalf("show failed: %v", err)
	}
	r.ClearOccluded()
	if r.Occluded() {
		t.Fatalf("expected Occluded() == false after ClearOccluded")
	}

	// TestOccluded must not call presentCall while goAside is active.
	r.occluded = true
	r.aside = "Present"
	called := false
	presentCall = func(sc, sync, flags uintptr, params *presentParameters) uintptr {
		called = true
		return 0
	}
	if !r.TestOccluded() || called {
		t.Fatalf("TestOccluded called presentCall while aside=%q", r.aside)
	}
	r.aside = ""

	// SetOnPresent fires on actual Present.
	var got []bool
	r.SetOnPresent(func(occ bool) { got = append(got, occ) })
	ret = dxgiStatusOccluded
	presentCall = func(sc, sync, flags uintptr, params *presentParameters) uintptr { return ret }
	if err := r.show(0); err != nil {
		t.Fatalf("show failed: %v", err)
	}
	ret = 0
	if err := r.show(0); err != nil {
		t.Fatalf("show failed: %v", err)
	}
	if len(got) != 2 || !got[0] || got[1] {
		t.Fatalf("SetOnPresent got %v, want [true false]", got)
	}
}
