package printing

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	printmodel "github.com/alex-bogatiuk/metapus/internal/domain/printing"
)

// takenPhoto is red on the left half and blue on the right, as the sensor saw
// it, with the orientation a phone writes.
func takenPhoto(t *testing.T, orientation byte) []byte {
	t.Helper()
	picture := image.NewRGBA(image.Rect(0, 0, 400, 200))
	for y := range 200 {
		for x := range 400 {
			c := color.RGBA{R: 255, A: 255}
			if x >= 200 {
				c = color.RGBA{B: 255, A: 255}
			}
			picture.SetRGBA(x, y, c)
		}
	}
	var out bytes.Buffer
	require.NoError(t, jpeg.Encode(&out, picture, nil))
	exif := []byte("\xff\xe1\x00\x22Exif\x00\x00MM\x00\x2a\x00\x00\x00\x08\x00\x01\x01\x12\x00\x03\x00\x00\x00\x01\x00" + string(orientation) + "\x00\x00\x00\x00\x00\x00")
	data := out.Bytes()
	return append(append([]byte{0xff, 0xd8}, exif...), data[2:]...)
}

func TestPhotoIsTurnedAsTaken(t *testing.T) {
	for orientation, want := range map[byte]struct {
		width, height int
		redX, redY    int
	}{1: {100, 50, 10, 25}, 3: {100, 50, 90, 25}, 6: {50, 100, 25, 10}, 8: {50, 100, 25, 90}} {
		photo, err := Photo(bytes.NewReader(takenPhoto(t, orientation)), 100, 1<<20)
		require.NoError(t, err)
		// A photograph is never made smaller than minPhotoSide.
		require.Equal(t, minPhotoSide, max(photo.Width, photo.Height), orientation)
		got, err := jpeg.Decode(bytes.NewReader(photo.Data))
		require.NoError(t, err)
		require.Equal(t, want.width > want.height, got.Bounds().Dx() > got.Bounds().Dy(), orientation)
		r, _, b, _ := got.At(want.redX*photo.Width/want.width, want.redY*photo.Height/want.height).RGBA()
		require.Greater(t, r, b, orientation)
	}
}

func TestPhotoFitsItsBudget(t *testing.T) {
	noise := image.NewRGBA(image.Rect(0, 0, 1200, 900))
	random := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // noise of a test
	for i := range noise.Pix {
		noise.Pix[i] = byte(random.Uint32())
	}
	var file bytes.Buffer
	require.NoError(t, png.Encode(&file, noise))
	photo, err := Photo(&file, 1000, 60_000)
	require.NoError(t, err)
	require.LessOrEqual(t, len(photo.Data), 60_000)

	_, err = Photo(strings.NewReader("\xff\xd8\xff\xe0 вмятина"), 1000, 60_000)
	require.ErrorIs(t, err, ErrPicture)
}

func TestPicturesOfAForm(t *testing.T) {
	data := SamplePrintData("Акт")
	data.Table.Figures = []printmodel.PrintPicture{{Caption: "Схема", MediaType: "image/png", Width: 1, Height: 1, Data: samplePicture}}
	renderer, err := NewRenderer()
	require.NoError(t, err)
	var page bytes.Buffer
	require.NoError(t, renderer.Render(&page, printmodel.TableTemplate, data))
	scheme, signature, photo := strings.Index(page.String(), "<figcaption>Схема"), strings.Index(page.String(), "sig-role\">"), strings.Index(page.String(), "<figcaption>Фото 1")
	require.Positive(t, scheme)
	require.Less(t, scheme, signature)
	require.Less(t, signature, photo)
	require.Equal(t, 2, strings.Count(page.String(), `src="data:image/png;base64,`))

	custom, err := renderer.RenderCustom(DefaultCustomBody, data)
	require.NoError(t, err)
	require.Contains(t, string(custom), "<figcaption>Фото 1")
	_, err = renderer.RenderCustom(`{{range .Table.Photos}}<img src="{{.Src}}" alt="{{.Caption}}">{{end}}`, data)
	require.NoError(t, err)

	var docx bytes.Buffer
	require.NoError(t, RenderDOCX(&docx, data))
	archive, err := zip.NewReader(bytes.NewReader(docx.Bytes()), int64(docx.Len()))
	require.NoError(t, err)
	media := 0
	for _, file := range archive.File {
		if strings.HasPrefix(file.Name, "word/media/") {
			media++
		}
	}
	require.Equal(t, 2, media)
}
