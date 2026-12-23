package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

func encodeTestJPEG(t *testing.T, fill func(x, y int) color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := 0; y < 180; y++ {
		for x := 0; x < 320; x++ {
			img.SetRGBA(x, y, fill(x, y))
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func TestApplyPrivacyMasks(t *testing.T) {
	frame := encodeTestJPEG(t, func(x, y int) color.RGBA { return color.RGBA{200, 200, 200, 255} })
	regions := []regionRect{{X1: 0.25, Y1: 0.25, X2: 0.75, Y2: 0.75}}
	masked, err := applyPrivacyMasks(frame, regions)
	if err != nil {
		t.Fatalf("mask frame: %v", err)
	}
	if leaked, err := applyPrivacyMasks([]byte("not a jpeg"), regions); err == nil || leaked != nil {
		t.Fatal("masking failure must not return the original frame")
	}
	if bytes.Equal(masked, frame) {
		t.Fatal("expected masked frame to differ")
	}
	img, err := jpeg.Decode(bytes.NewReader(masked))
	if err != nil {
		t.Fatalf("decode masked frame: %v", err)
	}
	r, g, b, _ := img.At(160, 90).RGBA()
	if r>>8 > 10 || g>>8 > 10 || b>>8 > 10 {
		t.Fatalf("expected masked center to be black, got %d/%d/%d", r>>8, g>>8, b>>8)
	}
	r, _, _, _ = img.At(5, 5).RGBA()
	if r>>8 < 100 {
		t.Fatalf("expected unmasked corner to remain bright, got %d", r>>8)
	}
}

func uniformGrid(value uint8) []uint8 {
	return bytes.Repeat([]uint8{value}, motionGridWidth*motionGridHeight)
}

// paint fills a w x h block of cells.
func paint(grid []uint8, gx, gy, w, h int, value uint8) []uint8 {
	for y := gy; y < gy+h; y++ {
		for x := gx; x < gx+w; x++ {
			grid[y*motionGridWidth+x] = value
		}
	}
	return grid
}

func TestGridFromJPEG(t *testing.T) {
	frame := encodeTestJPEG(t, func(x, y int) color.RGBA {
		if y >= 90 {
			return color.RGBA{220, 220, 220, 255}
		}
		return color.RGBA{30, 30, 30, 255}
	})
	grid, width, height, err := gridFromJPEG(frame)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if width != 320 || height != 180 || len(grid) != motionGridWidth*motionGridHeight {
		t.Fatalf("unexpected grid metadata: %dx%d len=%d", width, height, len(grid))
	}
	if top, bottom := grid[0], grid[len(grid)-1]; top > 40 || bottom < 210 {
		t.Fatalf("unexpected brightness: top=%d bottom=%d", top, bottom)
	}
	if _, _, _, err := gridFromJPEG([]byte("broken")); err == nil {
		t.Fatal("expected decode error")
	}
}

func TestGridCompare(t *testing.T) {
	ignored := []regionRect{{X1: 0, Y1: 0, X2: 0.5, Y2: 1}}
	tests := []struct {
		name            string
		current         []uint8
		ignores         []regionRect
		triggers        bool
		stirring, scene bool
	}{
		{name: "identical", current: uniformGrid(100)},
		{name: "small compact subject", current: paint(uniformGrid(100), 40, 25, 4, 3, 160), triggers: true, stirring: true},
		{name: "scattered noise", current: paint(paint(uniformGrid(100), 5, 5, 1, 1, 200), 50, 30, 1, 1, 200)},
		{name: "low contrast only wakes", current: paint(uniformGrid(100), 40, 25, 4, 3, 115), stirring: true},
		{name: "room gets brighter", current: uniformGrid(150)},
		{name: "subject while room gets brighter", current: paint(uniformGrid(150), 40, 25, 5, 5, 60), triggers: true, stirring: true},
		{name: "ignored region", current: paint(uniformGrid(100), 4, 4, 8, 8, 220), ignores: ignored},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			diff := newGridComparer(test.ignores).compare(uniformGrid(100), test.current, 25)
			if got := diff.triggers(0.03, 8); got != test.triggers {
				t.Errorf("triggers=%v want %v (%+v)", got, test.triggers, diff)
			}
			if diff.Stirring != test.stirring || diff.SceneChange != test.scene {
				t.Errorf("unexpected flags: %+v", diff)
			}
		})
	}
}

func TestGridCompareSceneChange(t *testing.T) {
	// Like an IR switch: every cell changes, but not by the same amount.
	current := uniformGrid(100)
	for i := range current {
		current[i] = uint8(40 + (i%3)*95)
	}
	diff := newGridComparer(nil).compare(uniformGrid(100), current, 25)
	if !diff.SceneChange || diff.triggers(0.03, 8) {
		t.Fatalf("a whole-frame change must not trigger: score=%.2f scene=%v", diff.Score, diff.SceneChange)
	}
	// A person close to the camera covers a lot, but not nearly everything.
	diff = newGridComparer(nil).compare(uniformGrid(100), paint(uniformGrid(100), 10, 0, 28, 36, 200), 25)
	if diff.SceneChange || !diff.triggers(0.03, 8) {
		t.Fatalf("a close subject must trigger: score=%.2f scene=%v", diff.Score, diff.SceneChange)
	}
}

func TestGridCompareBox(t *testing.T) {
	diff := newGridComparer(nil).compare(uniformGrid(100), paint(uniformGrid(100), 40, 20, 6, 6, 200), 25)
	want := [4]float64{40.0 / 64, 20.0 / 36, 46.0 / 64, 26.0 / 36}
	if diff.LargestBlob != 36 || diff.Box == nil || *diff.Box != want {
		t.Fatalf("unexpected area: blob=%d box=%v", diff.LargestBlob, diff.Box)
	}
}

func BenchmarkMotionSample(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 640, 360))
	for i := range img.Pix {
		img.Pix[i] = uint8(i * 7)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		b.Fatal(err)
	}
	comparer := newGridComparer(nil)
	previous := uniformGrid(100)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		grid, _, _, err := gridFromJPEG(buf.Bytes())
		if err != nil {
			b.Fatal(err)
		}
		comparer.compare(previous, grid, 25)
		previous = grid
	}
}
