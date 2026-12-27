package printforms

import (
	"bytes"
	"image/color"
	"image/png"
	"testing"

	"github.com/stretchr/testify/require"

	inspection "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/vehicle_inspection"
)

// The number of every damage stands at its place, and only there.
func TestSchemeMarksTheDamages(t *testing.T) {
	t.Parallel()
	picture, err := damageScheme([]inspection.Damage{{Zone: "roof", Kind: "dent"}, {Zone: "roof", Kind: "chip"}, {Zone: "front_bumper", Kind: "scratch"}})
	require.NoError(t, err)
	img, err := png.Decode(bytes.NewReader(picture.Data))
	require.NoError(t, err)
	require.Equal(t, picture.Width, img.Bounds().Dx())
	require.Equal(t, picture.Height, img.Bounds().Dy())
	// Beside the number, still inside its marker.
	at := func(p inspection.Point) color.Color {
		return color.RGBAModel.Convert(img.At(p[0]*schemeScale, (p[1]-inspection.MarkRadius+3)*schemeScale))
	}
	damages := map[inspection.Zone]int{"roof": 2, "front_bumper": 1}
	for _, zone := range inspection.CarScheme.Zones {
		n := damages[zone.Key]
		for _, p := range zone.Marks(max(n, 1)) {
			if n > 0 {
				require.Equal(t, color.Color(markerBg), at(p), zone.Key)
			} else {
				require.NotEqual(t, color.Color(markerBg), at(p), zone.Key)
			}
		}
	}
}
