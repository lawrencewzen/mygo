//go:build darwin

package metal

import (
	"image"
	"testing"

	"github.com/egoist/mygo/internal/gpu"
	"github.com/egoist/mygo/internal/gpu/gputest"
	"github.com/egoist/mygo/internal/scene"
)

func makeCheckerImage(w, h int) *scene.Image {
	pix := make([]byte, w*h*4)
	for y := range h {
		for x := range w {
			i := (y*w + x) * 4
			if (x/4+y/4)%2 == 0 {
				pix[i], pix[i+1], pix[i+2], pix[i+3] = 240, 80, 40, 255
			} else {
				pix[i], pix[i+1], pix[i+2], pix[i+3] = 30, 140, 240, 255
			}
		}
	}
	return scene.NewImage(&image.RGBA{Pix: pix, Stride: w * 4, Rect: image.Rect(0, 0, w, h)})
}

func makeSubRectTestImage(w, h int) *scene.Image {
	pix := make([]byte, w*h*4)
	for y := range h {
		for x := range w {
			i := (y*w + x) * 4
			if x >= 40 || y >= 34 {
				// Distinct bright magenta outside the cropped blur area to catch any leak.
				pix[i], pix[i+1], pix[i+2], pix[i+3] = 255, 0, 255, 255
			} else if (x+y)%2 == 0 {
				pix[i], pix[i+1], pix[i+2], pix[i+3] = 255, 220, 60, 255
			} else {
				pix[i], pix[i+1], pix[i+2], pix[i+3] = 20, 90, 200, 255
			}
		}
	}
	return scene.NewImage(&image.RGBA{Pix: pix, Stride: w * 4, Rect: image.Rect(0, 0, w, h)})
}

// TestBlurDynamicSigmaReusesTexture verifies that animating an image's blur
// sigma across frames with Down == 1 reuses the same cached Metal texture in
// place without growing the cache or reallocating, and matches CPU raster.
func TestBlurDynamicSigmaReusesTexture(t *testing.T) {
	r, err := newRenderer()
	if err != nil {
		t.Skip("no Metal:", err)
	}
	defer r.Release()

	img := makeCheckerImage(48, 36)
	var firstTex uintptr
	for i := range 20 {
		blur := float32(1.0) + float32(i)*0.1 // stays in Down == 1 range (< 4.0)
		s := &scene.Scene{
			Width: 64, Height: 48,
			Clear: scene.Color{R: 255, G: 255, B: 255, A: 255},
			Ops: []scene.Op{
				{Kind: scene.OpImage, Rect: scene.Rect{X: 8, Y: 6, W: 48, H: 36}, Image: img, Src: scene.Rect{W: 48, H: 36}, Blur: blur},
			},
		}
		pix, err := r.renderOffscreen(s)
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 || i == 10 || i == 19 {
			gputest.Compare(t, "dynamic blur", pix, s.Width*4, s)
		}
		bk := scene.ImageBlur(image.Rect(0, 0, 48, 36), blur)
		key := gpu.BlurKey{ImgID: img.ID(), Area: bk.Area, Down: bk.Down, Sigma: bk.Sigma, Radius: bk.Radius}
		e := r.blurCache.Lookup(key, img.Version(), 48, 36, r.frame, validBlurTexture)
		if e == nil {
			t.Fatalf("frame %d: missing blurCache entry for blur=%v", i, blur)
		}
		if i == 0 {
			firstTex = uintptr(e.Tex.tex)
		} else if uintptr(e.Tex.tex) != firstTex {
			t.Fatalf("frame %d: texture changed from %#x to %#x during sigma animation", i, firstTex, uintptr(e.Tex.tex))
		}
		if r.blurCache.Len() != 1 || r.blurCache.Bytes != 48*36*4 {
			t.Fatalf("frame %d: cache len=%d bytes=%d, want 1 and %d", i, r.blurCache.Len(), r.blurCache.Bytes, 48*36*4)
		}
		if r.blurTmp[1].tex != 0 {
			t.Fatalf("frame %d: blurTmp[1] was unexpectedly allocated for Down==1 skip path", i)
		}
	}
	if r.blurLib == 0 {
		t.Fatal("expected standalone blur.metal library to be compiled")
	}
}

// TestBlurDownOneSkipAndOversizedTmpEdges verifies that skipping the 1:1
// downsample copy when Down == 1 and running the linear-tap blur shader with
// oversized blurTmp textures or oversized source images never leaks pixels
// beyond PassLimit and matches CPU raster.
func TestBlurDownOneSkipAndOversizedTmpEdges(t *testing.T) {
	r, err := newRenderer()
	if err != nil {
		t.Skip("no Metal:", err)
	}
	defer r.Release()

	// Pre-populate blurTmp with oversized textures filled with bright magenta
	// so any linear-tap sample past PassLimit would immediately show up.
	pool(func() {
		if err := r.initGPU(); err != nil {
			t.Fatal(err)
		}
		const tmpW, tmpH = 256, 256
		garbage := make([]byte, tmpW*tmpH*4)
		for i := 0; i < len(garbage); i += 4 {
			// BGRA magenta opaque
			garbage[i], garbage[i+1], garbage[i+2], garbage[i+3] = 255, 0, 255, 255
		}
		for i := range r.blurTmp {
			tmp := &r.blurTmp[i]
			tmp.tex = r.newTexture(tmpW, tmpH, pixelFormatBGRA8Unorm, usageRenderTarget|usageShaderRead, garbage, tmpW*4)
			if tmp.tex == 0 {
				t.Fatal("cannot allocate oversized blurTmp")
			}
			tmp.w, tmp.h = tmpW, tmpH
		}
	})

	subImg := makeSubRectTestImage(80, 64)
	fullImg := makeCheckerImage(40, 34)
	down4Img := makeCheckerImage(48, 36)
	cases := []struct {
		name string
		s    *scene.Scene
	}{
		{
			name: "down1 full image blur 1.5",
			s: &scene.Scene{
				Width: 64, Height: 64,
				Ops: []scene.Op{
					{Kind: scene.OpImage, Rect: scene.Rect{X: 12, Y: 14, W: 40, H: 34}, Image: fullImg, Src: scene.Rect{W: 40, H: 34}, Blur: 1.5},
				},
			},
		},
		{
			name: "down1 full image blur 2.25",
			s: &scene.Scene{
				Width: 64, Height: 64,
				Ops: []scene.Op{
					{Kind: scene.OpImage, Rect: scene.Rect{X: 12, Y: 14, W: 40, H: 34}, Image: fullImg, Src: scene.Rect{W: 40, H: 34}, Blur: 2.25},
				},
			},
		},
		{
			name: "down1 subrect oversized src blur 3.0",
			s: &scene.Scene{
				Width: 64, Height: 64,
				Ops: []scene.Op{
					{Kind: scene.OpImage, Rect: scene.Rect{X: 12, Y: 14, W: 40, H: 34}, Image: subImg, Src: scene.Rect{W: 40, H: 34}, Blur: 3.0},
				},
			},
		},
		{
			name: "down2 oversized blurTmp blur 5.0",
			s: &scene.Scene{
				Width: 64, Height: 64,
				Ops: []scene.Op{
					{Kind: scene.OpImage, Rect: scene.Rect{X: 12, Y: 14, W: 40, H: 34}, Image: fullImg, Src: scene.Rect{W: 40, H: 34}, Blur: 5.0},
				},
			},
		},
		{
			name: "down4 large blur 9.5",
			s: &scene.Scene{
				Width: 64, Height: 64,
				Ops: []scene.Op{
					{Kind: scene.OpImage, Rect: scene.Rect{X: 8, Y: 14, W: 48, H: 36}, Image: down4Img, Src: scene.Rect{W: 48, H: 36}, Blur: 9.5},
				},
			},
		},
	}

	for _, tc := range cases {
		pix, err := r.renderOffscreen(tc.s)
		if err != nil {
			t.Fatal(err)
		}
		stride := tc.s.Width * 4
		gputest.Compare(t, tc.name, pix, stride, tc.s)
		// Background pixels outside the image must remain completely transparent.
		r := tc.s.Ops[0].Rect
		x0, y0 := int(r.X)-1, int(r.Y)-1
		x1, y1 := int(r.X+r.W), int(r.Y+r.H)
		for _, pt := range []image.Point{{0, 0}, {63, 0}, {0, 63}, {63, 63}, {x0, int(r.Y)}, {x1, int(r.Y)}, {int(r.X), y0}, {int(r.X), y1}} {
			off := pt.Y*stride + pt.X*4
			if pix[off+3] != 0 {
				t.Errorf("%s: border pixel %v alpha=%d, want 0 (BGRA=%v)", tc.name, pt, pix[off+3], pix[off:off+4])
			}
		}
	}
}

// TestBlurLinearTapBackdropClamp verifies the linear-tap clamp mode (Pass.Mode == 0)
// used by backdrop effects against CPU raster, including bright edge pixels and
// odd/even radii.
func TestBlurLinearTapBackdropClamp(t *testing.T) {
	r, err := newRenderer()
	if err != nil {
		t.Skip("no Metal:", err)
	}
	defer r.Release()

	for _, blur := range []float32{1.5, 2.5, 3.0, 6.0, 11.0} {
		fx := scene.EffectOp{Effect: gputest.LensEffect, Blur: blur}
		s := &scene.Scene{
			Width: 96, Height: 64,
			Clear: scene.Color{R: 255, G: 255, B: 255, A: 255},
			Effects: []scene.EffectOp{fx},
			Ops: []scene.Op{
				{Kind: scene.OpFill, Rect: scene.Rect{X: 0, Y: 0, W: 48, H: 64}, Color: scene.Color{R: 220, G: 40, B: 40, A: 255}},
				{Kind: scene.OpFill, Rect: scene.Rect{X: 48, Y: 0, W: 48, H: 64}, Color: scene.Color{R: 20, G: 180, B: 90, A: 255}},
				{Kind: scene.OpFill, Rect: scene.Rect{X: 20, Y: 10, W: 16, H: 44}, Color: scene.Color{R: 30, G: 60, B: 240, A: 255}},
				{Kind: scene.OpEffect, Rect: scene.Rect{X: 4, Y: 4, W: 88, H: 56}, Start: 0},
			},
		}
		pix, err := r.renderOffscreen(s)
		if err != nil {
			t.Fatal(err)
		}
		gputest.Compare(t, "backdrop clamp blur", pix, s.Width*4, s)
	}
}
