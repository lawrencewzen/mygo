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
}
