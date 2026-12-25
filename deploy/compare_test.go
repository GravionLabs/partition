package deploy

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// What two pictures may differ by and still count as the same: a pixel differs
// when one of its channels is off by more than channelTolerance, and a picture
// when more than pixelTolerance of its pixels do. A changed digit alone is some
// hundred pixels.
const (
	channelTolerance = 32
	pixelTolerance   = 100
)

// differing counts the pixels of two PNGs that differ. Pictures of two sizes
// differ in every pixel of the larger one.
func differing(a, b []byte) (int, error) {
	var images [2]*image.RGBA
	for i, data := range [][]byte{a, b} {
		src, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return 0, err
		}
		images[i] = image.NewRGBA(image.Rect(0, 0, src.Bounds().Dx(), src.Bounds().Dy()))
		draw.Draw(images[i], images[i].Bounds(), src, src.Bounds().Min, draw.Src)
	}
	x, y := images[0], images[1]
	if x.Bounds() != y.Bounds() {
		return max(x.Bounds().Dx()*x.Bounds().Dy(), y.Bounds().Dx()*y.Bounds().Dy()), nil
	}
	count := 0
	for i := 0; i < len(x.Pix); i += 4 {
		for c := range 4 {
			if d := int(x.Pix[i+c]) - int(y.Pix[i+c]); d > channelTolerance || d < -channelTolerance {
				count++
				break
			}
		}
	}
	return count, nil
}

// mismatch says why the committed picture at the path does not match the one
// taken now, "" when it does.
func mismatch(committed string, taken []byte) (string, error) {
	data, err := os.ReadFile(committed)
	if errors.Is(err, fs.ErrNotExist) {
		return "has no committed picture", nil
	} else if err != nil {
		return "", err
	}
	count, err := differing(data, taken)
	if err != nil || count <= pixelTolerance {
		return "", err
	}
	return fmt.Sprintf("no longer matches the page: %d pixels differ", count), nil
}

// pagesOf names the pages of the picture files, each once.
func pagesOf(files []string) []string {
	var pages []string
	for _, file := range files {
		name := strings.TrimSuffix(file, ".png")
		name = strings.TrimSuffix(strings.TrimSuffix(name, "-light"), "-dark")
		pages = append(pages, strings.TrimSuffix(name, "-narrow"))
	}
	slices.Sort(pages)
	return slices.Compact(pages)
}

// keep copies the named pictures out of the directory of a run, so that a
// person can look at them.
func keep(t *testing.T, to, from string, files []string) {
	t.Helper()
	if to == "" {
		return
	}
	if err := os.MkdirAll(to, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		data, err := os.ReadFile(filepath.Join(from, name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(to, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("the new pictures are in %s", to)
}

func TestMismatchOfPictures(t *testing.T) {
	// picture is grey, with a square of the side in another grey.
	picture := func(width, side int, base, square uint8) []byte {
		img := image.NewRGBA(image.Rect(0, 0, width, 100))
		draw.Draw(img, img.Bounds(), image.NewUniform(color.Gray{base}), image.Point{}, draw.Src)
		draw.Draw(img, image.Rect(0, 0, side, side), image.NewUniform(color.Gray{square}), image.Point{}, draw.Src)
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	committed := filepath.Join(t.TempDir(), "board-light.png")
	if err := os.WriteFile(committed, picture(200, 0, 200, 0), 0o644); err != nil {
		t.Fatal(err)
	}
	for what, taken := range map[string]struct {
		data []byte
		why  string
	}{
		"the same":            {picture(200, 0, 200, 0), ""},
		"a shade off":         {picture(200, 0, 230, 0), ""},
		"a few pixels":        {picture(200, 10, 200, 0), ""},
		"a changed area":      {picture(200, 11, 200, 0), "121 pixels"},
		"another size":        {picture(201, 0, 200, 0), "20100 pixels"},
		"everything repaints": {picture(200, 0, 100, 0), "20000 pixels"},
	} {
		why, err := mismatch(committed, taken.data)
		if err != nil || (taken.why == "") != (why == "") || !strings.Contains(why, taken.why) {
			t.Errorf("%s: %q, %v", what, why, err)
		}
	}
	if why, err := mismatch(committed+"x", nil); err != nil || why != "has no committed picture" {
		t.Errorf("a missing picture: %q, %v", why, err)
	}
	got := pagesOf([]string{"board-light.png", "board-narrow-dark.png", "item-flow-dark.png"})
	if want := []string{"board", "item-flow"}; !slices.Equal(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
}
