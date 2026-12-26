package deploy

import (
	"bytes"
	"cmp"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"slices"
	"testing"
)

// maxPicture is the size every picture screenshots.sh takes stays below, so
// that the site they are shown on loads quickly; none is committed. The longest
// page, the narrow dashboard with all its sections, needs a little over 400 kB.
const maxPicture = 500_000

// shrink returns the PNG with a palette of 256 colors: the most frequent ones
// that differ visibly, and for every other color the nearest of them. The pages
// are flat areas and text, so this is not to be seen.
func shrink(data []byte) ([]byte, error) {
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	rgba := image.NewRGBA(src.Bounds())
	draw.Draw(rgba, rgba.Bounds(), src, src.Bounds().Min, draw.Src)
	count := map[color.RGBA]int{}
	for i := 0; i < len(rgba.Pix); i += 4 {
		count[color.RGBA{rgba.Pix[i], rgba.Pix[i+1], rgba.Pix[i+2], rgba.Pix[i+3]}]++
	}
	colors := make([]color.RGBA, 0, len(count))
	for c := range count {
		colors = append(colors, c)
	}
	key := func(c color.RGBA) uint32 {
		return uint32(c.R)<<24 | uint32(c.G)<<16 | uint32(c.B)<<8 | uint32(c.A)
	}
	slices.SortFunc(colors, func(a, b color.RGBA) int {
		return cmp.Or(cmp.Compare(count[b], count[a]), cmp.Compare(key(a), key(b)))
	})
	var palette color.Palette
	// Colors closer than the distance share an entry, until that leaves room.
	for distance := 24; distance >= 0 && len(palette) < 256; distance -= 6 {
		for _, c := range colors {
			if len(palette) == 256 {
				break
			}
			if !slices.ContainsFunc(palette, func(p color.Color) bool { return apart(p.(color.RGBA), c) <= distance*distance }) {
				palette = append(palette, c)
			}
		}
	}
	out := image.NewPaletted(rgba.Bounds(), palette)
	draw.Draw(out, out.Bounds(), rgba, rgba.Bounds().Min, draw.Src)
	var buf bytes.Buffer
	err = (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&buf, out)
	return buf.Bytes(), err
}

func apart(a, b color.RGBA) int {
	r, g, bl := int(a.R)-int(b.R), int(a.G)-int(b.G), int(a.B)-int(b.B)
	return r*r + g*g + bl*bl
}

// A shrunk picture keeps its size in pixels and its areas, and needs fewer
// bytes than one of many colors.
func TestShrinkKeepsTheAreasOfAPicture(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 400, 200))
	for y := range 200 {
		for x := range 400 {
			c := color.RGBA{250, 250, 250, 255}
			if x >= 200 {
				c = color.RGBA{uint8(x), uint8(y), uint8(x * y), 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	small, err := shrink(buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	out, err := png.Decode(bytes.NewReader(small))
	if err != nil {
		t.Fatal(err)
	}
	if out.Bounds() != img.Bounds() || len(small) >= buf.Len() {
		t.Errorf("%v, %d of %d bytes", out.Bounds(), len(small), buf.Len())
	}
	if got := color.RGBAModel.Convert(out.At(10, 10)); got != (color.RGBA{250, 250, 250, 255}) {
		t.Errorf("the area became %v", got)
	}
}
