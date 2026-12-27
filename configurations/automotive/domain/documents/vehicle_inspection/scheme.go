package vehicle_inspection

import (
	_ "embed"
	"fmt"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
)

// Zone is a place of the car on the scheme. The scheme is one for all cars: it
// shows where to look, not the shape of the body.
type Zone string

// Point is a place on the scheme: x to the right, y down.
type Point [2]int

type SchemeZone struct {
	Key    Zone    `json:"key"`
	Label  string  `json:"label"`
	Points []Point `json:"points"`
	Glass  bool    `json:"glass"`
}

// Center is where the marker of a damage stands.
func (z SchemeZone) Center() Point {
	var c Point
	for _, p := range z.Points {
		c[0] += p[0]
		c[1] += p[1]
	}
	return Point{c[0] / len(z.Points), c[1] / len(z.Points)}
}

// Marks are the places of n markers of one zone, side by side.
func (z SchemeZone) Marks(n int) []Point {
	center := z.Center()
	marks := make([]Point, n)
	for i := range marks {
		marks[i] = Point{center[0] + (2*i-n+1)*MarkRadius, center[1]}
	}
	return marks
}

// MarkRadius is the size of a marker in the units of the scheme.
const MarkRadius = 14

// SchemeLabel is a note of the scheme, in the middle of the line at its place.
type SchemeLabel struct {
	Text string `json:"text"`
	At   Point  `json:"at"`
}

type Scheme struct {
	Width  int           `json:"width"`
	Height int           `json:"height"`
	Labels []SchemeLabel `json:"labels"`
	Zones  []SchemeZone  `json:"zones"`
}

// The form draws the same file: frontend/configuration/automotive/lib/vehicle-scheme.json.
//
//go:embed scheme.json
var schemeFile []byte

// CarScheme is the scheme of the damages.
var CarScheme = readScheme()

func readScheme() Scheme {
	var s Scheme
	if err := json.Unmarshal(schemeFile, &s); err != nil {
		panic(fmt.Sprintf("vehicle scheme: %v", err)) // embedded at build time
	}
	return s
}

// Find gives a zone of the scheme by its key.
func (s Scheme) Find(key Zone) (SchemeZone, bool) {
	for _, z := range s.Zones {
		if z.Key == key {
			return z, true
		}
	}
	return SchemeZone{}, false
}
