package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
)

const (
	motionGridWidth  = 64
	motionGridHeight = 36
	// sceneChangeFraction marks a whole-frame change (IR switch, exposure jump,
	// camera move) that no single subject plausibly causes. Brightness correction
	// hides part of such a change, so the corrected fraction only has to exceed
	// what a subject usually covers.
	sceneChangeFraction          = 0.8
	sceneChangeCorrectedFraction = 0.3
	// stirringMinCells is the small, low-contrast change that wakes sleeping
	// insights without being strong enough to record an event.
	stirringMinCells = 4
)

// motionDiff describes how one sampled grid differs from an earlier one.
type motionDiff struct {
	Score       float64     // changed fraction of cells outside ignore regions
	LargestBlob int         // cells in the largest connected changed area
	Stirring    bool        // weaker change, useful only as a wake-up hint
	SceneChange bool        // nearly everything changed; not subject motion
	Box         *[4]float64 // normalized bounds of the significant areas
}

// triggers reports event-worthy motion: a large total change, or one compact
// area of at least minBlob cells (a cat covers far less than the total threshold).
func (m motionDiff) triggers(threshold float64, minBlob int) bool {
	if m.SceneChange {
		return false
	}
	return m.Score >= threshold || (minBlob > 0 && m.LargestBlob >= minBlob)
}

// gridComparer compares sampled grids using reusable buffers. It is not safe
// for concurrent use.
type gridComparer struct {
	ignored []bool
	usable  int
	changed []bool
	queue   []int
}

func newGridComparer(ignores []regionRect) *gridComparer {
	cells := motionGridWidth * motionGridHeight
	c := &gridComparer{ignored: make([]bool, cells), changed: make([]bool, cells), queue: make([]int, 0, cells)}
	for i := range c.ignored {
		c.ignored[i] = ignoredGridCell(i%motionGridWidth, i/motionGridWidth, ignores)
		if !c.ignored[i] {
			c.usable++
		}
	}
	return c
}

func (c *gridComparer) compare(previous, current []uint8, pixelDelta int) motionDiff {
	if len(previous) != len(c.ignored) || len(current) != len(c.ignored) || c.usable == 0 {
		return motionDiff{}
	}
	shift := c.brightnessShift(previous, current)
	stirDelta := max(6, pixelDelta/2)
	changed, stirring, uncorrected := 0, 0, 0
	for i := range current {
		c.changed[i] = false
		if c.ignored[i] {
			continue
		}
		raw := int(current[i]) - int(previous[i])
		if max(raw, -raw) >= pixelDelta {
			uncorrected++
		}
		delta := max(raw-shift, shift-raw)
		if delta >= stirDelta {
			stirring++
		}
		if delta >= pixelDelta {
			c.changed[i] = true
			changed++
		}
	}
	diff := motionDiff{Score: float64(changed) / float64(c.usable), Stirring: stirring >= stirringMinCells}
	if diff.Score >= sceneChangeCorrectedFraction && float64(max(changed, uncorrected)) >= sceneChangeFraction*float64(c.usable) {
		diff.SceneChange = true
		return diff
	}
	if changed > 0 {
		diff.LargestBlob, diff.Box = c.significantArea()
	}
	return diff
}

// brightnessShift returns the median cell change. Subtracting it cancels clouds,
// lamps and auto-exposure; a median is unaffected by a subject filling less than
// half of the frame.
func (c *gridComparer) brightnessShift(previous, current []uint8) int {
	var histogram [511]int
	for i := range current {
		if !c.ignored[i] {
			histogram[int(current[i])-int(previous[i])+255]++
		}
	}
	seen := 0
	for value, count := range histogram {
		seen += count
		if seen*2 >= c.usable {
			return value - 255
		}
	}
	return 0
}

// significantArea flood-fills changed cells (consuming c.changed) and returns the
// largest blob size plus the bounds of every blob at least a quarter that large.
func (c *gridComparer) significantArea() (int, *[4]float64) {
	type blob struct{ size, minX, minY, maxX, maxY int }
	var blobs []blob
	largest := 0
	for start := range c.changed {
		if !c.changed[start] {
			continue
		}
		c.changed[start] = false
		c.queue = append(c.queue[:0], start)
		b := blob{minX: motionGridWidth, minY: motionGridHeight, maxX: -1, maxY: -1}
		for head := 0; head < len(c.queue); head++ {
			gx, gy := c.queue[head]%motionGridWidth, c.queue[head]/motionGridWidth
			b.size++
			b.minX, b.maxX = min(b.minX, gx), max(b.maxX, gx)
			b.minY, b.maxY = min(b.minY, gy), max(b.maxY, gy)
			for ny := max(0, gy-1); ny <= min(motionGridHeight-1, gy+1); ny++ {
				for nx := max(0, gx-1); nx <= min(motionGridWidth-1, gx+1); nx++ {
					if i := ny*motionGridWidth + nx; c.changed[i] {
						c.changed[i] = false
						c.queue = append(c.queue, i)
					}
				}
			}
		}
		blobs = append(blobs, b)
		largest = max(largest, b.size)
	}
	bounds := blob{minX: motionGridWidth, minY: motionGridHeight, maxX: -1, maxY: -1}
	for _, b := range blobs {
		if b.size*4 < largest {
			continue
		}
		bounds.minX, bounds.maxX = min(bounds.minX, b.minX), max(bounds.maxX, b.maxX)
		bounds.minY, bounds.maxY = min(bounds.minY, b.minY), max(bounds.maxY, b.maxY)
	}
	return largest, &[4]float64{
		float64(bounds.minX) / motionGridWidth,
		float64(bounds.minY) / motionGridHeight,
		float64(bounds.maxX+1) / motionGridWidth,
		float64(bounds.maxY+1) / motionGridHeight,
	}
}

func ignoredGridCell(gx, gy int, ignores []regionRect) bool {
	cx := (float64(gx) + 0.5) / motionGridWidth
	cy := (float64(gy) + 0.5) / motionGridHeight
	for _, region := range ignores {
		if cx >= region.X1 && cx <= region.X2 && cy >= region.Y1 && cy <= region.Y2 {
			return true
		}
	}
	return false
}

// gridFromJPEG returns the mean brightness of each grid cell and the image size.
// Averaging suppresses the sensor noise that point sampling would report as motion.
func gridFromJPEG(data []byte) ([]uint8, int, int, error) {
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("decode JPEG: %w", err)
	}
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return nil, 0, 0, errors.New("empty JPEG image")
	}
	var luma []uint8
	var stride int
	switch source := img.(type) {
	case *image.YCbCr:
		luma, stride = source.Y[source.YOffset(bounds.Min.X, bounds.Min.Y):], source.YStride
	case *image.Gray:
		luma, stride = source.Pix[source.PixOffset(bounds.Min.X, bounds.Min.Y):], source.Stride
	default:
		gray := image.NewGray(image.Rect(0, 0, width, height))
		draw.Draw(gray, gray.Bounds(), img, bounds.Min, draw.Src)
		luma, stride = gray.Pix, gray.Stride
	}
	grid := make([]uint8, motionGridWidth*motionGridHeight)
	for gy := 0; gy < motionGridHeight; gy++ {
		y1 := gy * height / motionGridHeight
		y2 := max(y1+1, (gy+1)*height/motionGridHeight)
		for gx := 0; gx < motionGridWidth; gx++ {
			x1 := gx * width / motionGridWidth
			x2 := max(x1+1, (gx+1)*width/motionGridWidth)
			sum, count := 0, 0
			// Every second pixel is enough for a stable mean.
			for y := y1; y < y2; y += 2 {
				for _, value := range luma[y*stride+x1 : y*stride+x2] {
					sum += int(value)
				}
				count += x2 - x1
			}
			grid[gy*motionGridWidth+gx] = uint8(sum / count)
		}
	}
	return grid, width, height, nil
}

// applyPrivacyMasks blacks out the regions. It returns an error rather than the
// original frame when masking fails, so callers never leak a private area.
func applyPrivacyMasks(frame []byte, regions []regionRect) ([]byte, error) {
	if len(regions) == 0 {
		return frame, nil
	}
	img, err := jpeg.Decode(bytes.NewReader(frame))
	if err != nil {
		return nil, fmt.Errorf("mask private regions: %w", err)
	}
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(canvas, canvas.Bounds(), img, bounds.Min, draw.Src)
	black := image.NewUniform(color.RGBA{0, 0, 0, 255})
	for _, region := range regions {
		area := image.Rect(int(region.X1*float64(width)), int(region.Y1*float64(height)),
			int(region.X2*float64(width)), int(region.Y2*float64(height)))
		draw.Draw(canvas, area, black, image.Point{}, draw.Src)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, canvas, &jpeg.Options{Quality: 85}); err != nil {
		return nil, fmt.Errorf("mask private regions: %w", err)
	}
	return buf.Bytes(), nil
}
