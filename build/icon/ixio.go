//go:build ignore

// ixio draws Ixio's icons: the "i" of the ixio.com mark, a square dot over a
// square stem, in the site's lavender and ink. From the repository's root:
//
//	go run build/icon/ixio.go
//
// It writes the Mac app's icon (build/darwin/ixio.icns, through iconutil),
// the picture the app sets at run time and Linux's window icon
// (internal/gui/icon-1024.png and icon-256.png), and the menu bar's glyph,
// its hop and the Linux bar's sizes under the bird's file names, so nothing
// that loads them changes (internal/gui/tray.png, trayflap/, traylinux/).
// Everything is drawn from the same shapes at each size, so an edge is
// anti-aliased there and no size is a scaled copy of another.
package main

import (
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
)

var (
	lavender = color.NRGBA{190, 194, 255, 255} // the site's icon tile
	ink      = color.NRGBA{1, 5, 7, 255}       // and its glyph
)

// The mark on the site's 1024 grid (web/public/app-icons/ixio/1024-maskable.png):
// a dot, a gap and a stem, 102 wide, in the middle of the tile.
const (
	markX0, markX1 = 461.0, 563.0
	dotY0, dotY1   = 257.0, 340.0
	stemY0, stemY1 = 398.0, 767.0
)

// A shape is a signed distance (negative inside) and a colour.
type shape struct {
	d   func(x, y float64) float64
	col color.NRGBA
}

// box is the signed distance to the rectangle x0..x1 by y0..y1, its corners
// rounded by r.
func box(x0, y0, x1, y1, r float64) func(x, y float64) float64 {
	cx, cy := (x0+x1)/2, (y0+y1)/2
	hw, hh := (x1-x0)/2-r, (y1-y0)/2-r
	return func(x, y float64) float64 {
		qx, qy := math.Abs(x-cx)-hw, math.Abs(y-cy)-hh
		return math.Hypot(math.Max(qx, 0), math.Max(qy, 0)) + math.Min(math.Max(qx, qy), 0) - r
	}
}

// render draws the shapes, in order, on a size x size picture: a pixel is as
// covered as its centre's distance to the edge says.
func render(size int, shapes []shape) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			x, y := float64(px)+0.5, float64(py)+0.5
			var r, g, b, a float64 // premultiplied
			for _, s := range shapes {
				c := math.Min(math.Max(0.5-s.d(x, y), 0), 1)
				if c == 0 {
					continue
				}
				sa := c * float64(s.col.A) / 255
				r = r*(1-sa) + sa*float64(s.col.R)/255
				g = g*(1-sa) + sa*float64(s.col.G)/255
				b = b*(1-sa) + sa*float64(s.col.B)/255
				a = a*(1-sa) + sa
			}
			if a == 0 {
				continue
			}
			img.SetNRGBA(px, py, color.NRGBA{
				uint8(math.Round(r / a * 255)), uint8(math.Round(g / a * 255)),
				uint8(math.Round(b / a * 255)), uint8(math.Round(a * 255)),
			})
		}
	}
	return img
}

// appIcon is the Mac's tile: macOS draws no mask round a picture it is given,
// so the rounded square (824 of 1024, a 185 corner) and its margin are in it.
func appIcon(size int) *image.NRGBA {
	s := float64(size) / 1024
	const tile = 824.0 / 1024
	// the mark sits where it does on the site's full-bleed icon, in the tile
	mx := func(v float64) float64 { return (512 + (v-512)*tile) * s }
	return render(size, []shape{
		{box(100*s, 100*s, 924*s, 924*s, 185*s), lavender},
		{box(mx(markX0), mx(dotY0), mx(markX1), mx(dotY1), 0), ink},
		{box(mx(markX0), mx(stemY0), mx(markX1), mx(stemY1), 0), ink},
	})
}

// trayGlyph is the menu bar's "i" on a 44 point canvas (22pt at 2x): 31 high
// and 8 wide, the dot lifted by hop points. Black on transparency, which the
// Mac takes as a template and the Linux bar tints.
func trayGlyph(size int, hop float64) *image.NRGBA {
	s := float64(size) / 44
	return render(size, []shape{
		{box(18*s, (6-hop)*s, 26*s, (13-hop)*s, 0), color.NRGBA{0, 0, 0, 255}},
		{box(18*s, 17*s, 26*s, 37*s, 0), color.NRGBA{0, 0, 0, 255}},
	})
}

func write(path string, img image.Image) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		panic(err)
	}
	f, err := os.Create(path)
	if err != nil {
		panic(err)
	}
	defer f.Close()
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(f, img); err != nil {
		panic(err)
	}
}

func main() {
	// the Mac's icon file: the sizes of an iconset, then iconutil
	set, err := os.MkdirTemp("", "ixio-*.iconset")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(set)
	for _, e := range []struct {
		name string
		size int
	}{
		{"icon_16x16", 16}, {"icon_16x16@2x", 32}, {"icon_32x32", 32}, {"icon_32x32@2x", 64},
		{"icon_128x128", 128}, {"icon_128x128@2x", 256}, {"icon_256x256", 256}, {"icon_256x256@2x", 512},
		{"icon_512x512", 512}, {"icon_512x512@2x", 1024},
	} {
		write(filepath.Join(set, e.name+".png"), appIcon(e.size))
	}
	if out, err := exec.Command("iconutil", "-c", "icns", set, "-o", "build/darwin/ixio.icns").CombinedOutput(); err != nil {
		panic(fmt.Sprintf("iconutil: %v: %s", err, out))
	}

	// what the app sets at run time (no Assets.car in an Ixio.app), and Linux's
	write("internal/gui/icon-1024.png", appIcon(1024))
	write("internal/gui/icon-256.png", appIcon(256))

	// the menu bar: the glyph, and the dot's hop while requests go through
	write("internal/gui/tray.png", trayGlyph(44, 0))
	const frames = 29
	for i := 0; i < frames; i++ {
		hop := math.Round(4 * math.Sin(math.Pi*float64(i)/(frames-1)))
		write(fmt.Sprintf("internal/gui/trayflap/flap-%02d.png", i+1), trayGlyph(44, hop))
	}
	// a Linux bar's sizes (tinted at run time from the alpha)
	for _, s := range []int{16, 20, 22, 24, 32, 40, 44, 48, 64} {
		write(fmt.Sprintf("internal/gui/traylinux/bird-%d.png", s), trayGlyph(s, 0))
	}
	fmt.Println("wrote build/darwin/ixio.icns, internal/gui/icon-{1024,256}.png, tray.png, trayflap/, traylinux/")
}
