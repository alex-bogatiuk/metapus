package printing

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif" // decoder of an attached picture
	"image/jpeg"
	_ "image/png" // decoder of an attached picture
	"io"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // decoder of an attached picture

	printmodel "github.com/alex-bogatiuk/metapus/internal/domain/printing"
)

const (
	// MaxPagePictures bounds the bytes of all pictures of one page: in base64
	// they take a third more, and the page with them must fit the 4 MiB the
	// PDF service accepts.
	MaxPagePictures = 2_600_000
	// maxPhotoFile and maxPhotoPixels bound the memory of one decoding. A
	// 50-megapixel photograph of a phone fits.
	maxPhotoFile   = 50 << 20
	maxPhotoPixels = 64_000_000
	minPhotoSide   = 160
)

// ErrPicture marks a file that cannot be printed as a picture: damaged, of an
// unknown format or too large.
var ErrPicture = errors.New("not a printable picture")

// decoding lets two photographs be unpacked at a time, whatever the number of
// people who print.
var decoding = make(chan struct{}, 2)

// Photo prepares an attached photograph for a print form: turned the way it
// was taken, on white, no larger than maxSide pixels and maxBytes. The file
// itself stays as it is.
func Photo(content io.Reader, maxSide, maxBytes int) (printmodel.PrintPicture, error) {
	data, err := io.ReadAll(io.LimitReader(content, maxPhotoFile+1))
	if err != nil {
		return printmodel.PrintPicture{}, fmt.Errorf("read picture: %w", err)
	}
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return printmodel.PrintPicture{}, fmt.Errorf("%w: %w", ErrPicture, err)
	}
	if len(data) > maxPhotoFile || config.Width <= 0 || config.Height <= 0 || config.Width > maxPhotoPixels/config.Height {
		return printmodel.PrintPicture{}, fmt.Errorf("%w: %d × %d is too large", ErrPicture, config.Width, config.Height)
	}
	decoding <- struct{}{}
	defer func() { <-decoding }()
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return printmodel.PrintPicture{}, fmt.Errorf("%w: %w", ErrPicture, err)
	}
	orientation := 1
	if format == "jpeg" {
		orientation = jpegOrientation(data)
	}
	for side := max(maxSide, minPhotoSide); ; side = side * 3 / 4 {
		picture := turn(shrink(source, side), orientation)
		for _, quality := range []int{82, 68, 54, 40} {
			var out bytes.Buffer
			if err := jpeg.Encode(&out, picture, &jpeg.Options{Quality: quality}); err != nil {
				return printmodel.PrintPicture{}, fmt.Errorf("encode picture: %w", err)
			}
			if out.Len() <= maxBytes || side <= minPhotoSide && quality == 40 {
				return printmodel.PrintPicture{MediaType: "image/jpeg", Width: picture.Rect.Dx(), Height: picture.Rect.Dy(), Data: out.Bytes()}, nil
			}
		}
	}
}

func shrink(source image.Image, side int) *image.RGBA {
	bounds := source.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if longest := max(width, height); longest > side {
		width, height = max(1, width*side/longest), max(1, height*side/longest)
	}
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(out, out.Rect, image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.BiLinear.Scale(out, out.Rect, source, bounds, draw.Over, nil)
	return out
}

// turn applies the EXIF orientation: a phone stores a photograph as the
// sensor saw it and only notes how it was held.
func turn(source *image.RGBA, orientation int) *image.RGBA {
	if orientation < 2 || orientation > 8 {
		return source
	}
	w, h := source.Rect.Dx(), source.Rect.Dy()
	width, height := w, h
	if orientation > 4 {
		width, height = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range h {
		for x := range w {
			dx, dy := x, y
			switch orientation {
			case 2:
				dx = w - 1 - x
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dy = h - 1 - y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			out.SetRGBA(dx, dy, source.RGBAAt(x, y))
		}
	}
	return out
}

// jpegOrientation reads tag 0x0112 of the first EXIF segment; 1, as taken,
// when there is none.
func jpegOrientation(data []byte) int {
	for at := 2; at+4 <= len(data) && data[at] == 0xFF; {
		marker, size := data[at+1], int(binary.BigEndian.Uint16(data[at+2:]))
		if marker == 0xDA || size < 2 || at+2+size > len(data) {
			break
		}
		segment := data[at+4 : at+2+size]
		at += 2 + size
		if marker != 0xE1 || !bytes.HasPrefix(segment, []byte("Exif\x00\x00")) {
			continue
		}
		tiff := segment[6:]
		if len(tiff) < 8 {
			break
		}
		var order binary.ByteOrder = binary.BigEndian
		if tiff[0] == 'I' {
			order = binary.LittleEndian
		}
		first := uint64(order.Uint32(tiff[4:]))
		if first+2 > uint64(len(tiff)) {
			break
		}
		entries := tiff[first:]
		for i := range int(order.Uint16(entries)) {
			entry := 2 + i*12
			if entry+12 > len(entries) {
				break
			}
			if order.Uint16(entries[entry:]) == 0x0112 {
				return int(order.Uint16(entries[entry+8:]))
			}
		}
		break
	}
	return 1
}
