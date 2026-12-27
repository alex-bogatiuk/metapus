package printforms

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strconv"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"

	inspection "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/vehicle_inspection"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
)

const schemeScale = 2 // pixels in a unit of the scheme, for a sharp print

var (
	outline  = color.RGBA{R: 0x4b, G: 0x55, B: 0x63, A: 0xff}
	body     = color.RGBA{R: 0xf3, G: 0xf4, B: 0xf6, A: 0xff}
	glass    = color.RGBA{R: 0xdb, G: 0xe4, B: 0xee, A: 0xff}
	damaged  = color.RGBA{R: 0xfe, G: 0xca, B: 0xca, A: 0xff}
	markerBg = color.RGBA{R: 0xb9, G: 0x1c, B: 0x1c, A: 0xff}
)

// damageScheme draws the car with the numbers of the damages at their places.
func damageScheme(damages []inspection.Damage) (printing.PrintPicture, error) {
	scheme := inspection.CarScheme
	img := image.NewRGBA(image.Rect(0, 0, scheme.Width*schemeScale, scheme.Height*schemeScale))
	draw.Draw(img, img.Rect, image.White, image.Point{}, draw.Src)
	marks := map[inspection.Zone][]int{}
	for i, d := range damages {
		marks[d.Zone] = append(marks[d.Zone], i+1)
	}
	parsed, err := opentype.Parse(gobold.TTF)
	if err != nil {
		return printing.PrintPicture{}, fmt.Errorf("read the font of the scheme: %w", err)
	}
	face, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: 15 * schemeScale, DPI: 72})
	if err != nil {
		return printing.PrintPicture{}, fmt.Errorf("read the font of the scheme: %w", err)
	}
	defer func() { _ = face.Close() }()
	for _, zone := range scheme.Zones {
		fill := body
		if zone.Glass {
			fill = glass
		}
		if len(marks[zone.Key]) > 0 {
			fill = damaged
		}
		polygon(img, zone.Points, fill)
		for i, p := range zone.Points {
			line(img, p, zone.Points[(i+1)%len(zone.Points)])
		}
	}
	text := func(ink *image.Uniform, at inspection.Point, drop int, value string) {
		pen := font.Drawer{Dst: img, Src: ink, Face: face}
		pen.Dot = fixed.Point26_6{X: fixed.I(at[0]*schemeScale) - pen.MeasureString(value)/2, Y: fixed.I((at[1] + drop) * schemeScale)}
		pen.DrawString(value)
	}
	for _, label := range scheme.Labels {
		text(image.NewUniform(outline), label.At, 0, label.Text)
	}
	// The markers go last: a neighbouring zone must not cover them.
	for _, zone := range scheme.Zones {
		numbers := marks[zone.Key]
		for i, at := range zone.Marks(len(numbers)) {
			disc(img, at)
			text(image.White, at, 5, strconv.Itoa(numbers[i]))
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		return printing.PrintPicture{}, fmt.Errorf("draw the scheme of damages: %w", err)
	}
	return printing.PrintPicture{Caption: "Схема повреждений. Номера — строки раздела «Повреждения»", MediaType: "image/png", Width: img.Rect.Dx(), Height: img.Rect.Dy(), Data: out.Bytes()}, nil
}

// shape fills a figure. Only the box around it is rasterized: the scheme has
// hundreds of short lines, and each would otherwise cost the whole canvas.
func shape(img *image.RGBA, fill color.Color, points ...[2]float32) {
	low, high := points[0], points[0]
	for _, p := range points[1:] {
		low[0], low[1] = min(low[0], p[0]), min(low[1], p[1])
		high[0], high[1] = max(high[0], p[0]), max(high[1], p[1])
	}
	box := image.Rect(int(low[0]), int(low[1]), int(high[0])+1, int(high[1])+1).Intersect(img.Rect)
	if box.Empty() {
		return
	}
	x, y := float32(box.Min.X), float32(box.Min.Y)
	r := vector.NewRasterizer(box.Dx(), box.Dy())
	r.MoveTo(points[0][0]-x, points[0][1]-y)
	for _, p := range points[1:] {
		r.LineTo(p[0]-x, p[1]-y)
	}
	r.ClosePath()
	r.Draw(img, box, image.NewUniform(fill), image.Point{})
}

func polygon(img *image.RGBA, points []inspection.Point, fill color.Color) {
	at := make([][2]float32, len(points))
	for i, p := range points {
		at[i] = [2]float32{float32(p[0] * schemeScale), float32(p[1] * schemeScale)}
	}
	shape(img, fill, at...)
}

func line(img *image.RGBA, from, to inspection.Point) {
	x, y := float32(to[0]-from[0]), float32(to[1]-from[1])
	length := float32(math.Hypot(float64(x), float64(y)))
	if length == 0 {
		return
	}
	// Half of a line of one and a half units, across it.
	dx, dy := -y/length*.75*schemeScale, x/length*.75*schemeScale
	ax, ay := float32(from[0]*schemeScale), float32(from[1]*schemeScale)
	bx, by := float32(to[0]*schemeScale), float32(to[1]*schemeScale)
	shape(img, outline, [2]float32{ax + dx, ay + dy}, [2]float32{bx + dx, by + dy}, [2]float32{bx - dx, by - dy}, [2]float32{ax - dx, ay - dy})
}

func disc(img *image.RGBA, at inspection.Point) {
	const corners = 32
	points := make([][2]float32, corners)
	for i := range points {
		sin, cos := math.Sincos(2 * math.Pi * float64(i) / corners)
		points[i] = [2]float32{float32((float64(at[0]) + cos*(inspection.MarkRadius-1)) * schemeScale), float32((float64(at[1]) + sin*(inspection.MarkRadius-1)) * schemeScale)}
	}
	shape(img, markerBg, points...)
}
