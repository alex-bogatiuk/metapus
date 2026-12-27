package vehicle_inspection_test

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/require"

	inspection "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/vehicle_inspection"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

func act() *inspection.VehicleInspection {
	return &inspection.VehicleInspection{Document: entity.NewDocument(), VehicleID: new(id.New()), ClientName: "Иван", AdvisorID: new(id.New()), Mileage: 45210, FuelLevel: "half",
		Equipment: []inspection.Equipment{{LineID: id.New(), EquipmentID: id.New()}},
		Damages:   []inspection.Damage{{LineID: id.New(), Zone: "front_bumper", Kind: "dent"}},
		Findings:  []inspection.Finding{{LineID: id.New(), Description: " Изношены колодки "}},
	}
}

func TestActValidation(t *testing.T) {
	t.Parallel()
	good := act()
	require.NoError(t, good.Validate(t.Context()))
	require.NoError(t, good.CanPost(t.Context()))
	require.Equal(t, inspection.Present, good.Equipment[0].Presence)
	require.Equal(t, "Изношены колодки", good.Findings[0].Description)
	for name, change := range map[string]func(*inspection.VehicleInspection){
		"negative mileage": func(v *inspection.VehicleInspection) { v.Mileage = -1 },
		"unknown fuel":     func(v *inspection.VehicleInspection) { v.FuelLevel = "some" },
		"unknown presence": func(v *inspection.VehicleInspection) { v.Equipment[0].Presence = "maybe" },
		"item twice":       func(v *inspection.VehicleInspection) { v.Equipment = append(v.Equipment, v.Equipment[0]) },
		"unknown place":    func(v *inspection.VehicleInspection) { v.Damages[0].Zone = "wing" },
		"unknown damage":   func(v *inspection.VehicleInspection) { v.Damages[0].Kind = "" },
		"empty finding":    func(v *inspection.VehicleInspection) { v.Findings[0].Description = " " },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			v := act()
			change(v)
			require.Error(t, v.Validate(t.Context()))
		})
	}
}

// A draft may be incomplete. A signature needs what the client answers for.
func TestActIsCompleteToSign(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*inspection.VehicleInspection){
		"car":     func(v *inspection.VehicleInspection) { v.VehicleID = nil },
		"client":  func(v *inspection.VehicleInspection) { v.ClientName = " " },
		"advisor": func(v *inspection.VehicleInspection) { v.AdvisorID = nil },
		"fuel":    func(v *inspection.VehicleInspection) { v.FuelLevel = "" },
		"mileage": func(v *inspection.VehicleInspection) { v.Mileage = 0 },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			v := act()
			change(v)
			require.NoError(t, v.Validate(t.Context()))
			require.Error(t, v.CanPost(t.Context()))
		})
	}
	v := act()
	v.Mileage, v.Description = 0, "Одометр не читается"
	require.NoError(t, v.CanPost(t.Context()))
}

// The form and the print show one scheme, and its marks stay on it.
func TestSchemeIsTheOneOfTheForm(t *testing.T) {
	t.Parallel()
	server, err := os.ReadFile("scheme.json")
	require.NoError(t, err)
	form, err := os.ReadFile("../../../../../frontend/configuration/automotive/lib/vehicle-scheme.json")
	require.NoError(t, err)
	require.JSONEq(t, string(server), string(form))
	seen := map[inspection.Zone]bool{}
	for _, zone := range inspection.CarScheme.Zones {
		require.False(t, seen[zone.Key], zone.Key)
		seen[zone.Key] = true
		require.NotEmpty(t, zone.Label, zone.Key)
		require.GreaterOrEqual(t, len(zone.Points), 3, zone.Key)
		for _, p := range zone.Points {
			require.True(t, p[0] >= 0 && p[0] <= inspection.CarScheme.Width && p[1] >= 0 && p[1] <= inspection.CarScheme.Height, zone.Key)
		}
	}
}

type revisions struct {
	last  *inspection.Revision
	files []id.ID
}

func (r *revisions) Last(context.Context, id.ID) (*inspection.Revision, error) { return r.last, nil }

func (r *revisions) Add(_ context.Context, _ id.ID, number int, _ id.ID, digest string, _ []byte, files []id.ID) error {
	r.last = &inspection.Revision{Number: number, Digest: digest}
	r.files = append(r.files, files...)
	return nil
}

func (r *revisions) Signed(context.Context, id.ID, []id.ID) ([]id.ID, error) { return r.files, nil }

func TestSignatures(t *testing.T) {
	t.Parallel()
	store, v, by := &revisions{}, act(), id.New()
	photo, scan := id.New(), id.New()
	content := func() inspection.Content {
		return inspection.Content{Act: *v, Names: map[string]string{v.VehicleID.String(): "Golf"}, Files: []inspection.File{{ID: photo, Name: "dent.jpg", SHA256: "aa"}}}
	}
	sign := func(c inspection.Content) int {
		require.NoError(t, inspection.Sign(t.Context(), store, v, c, by))
		return v.Revision
	}
	require.Equal(t, 1, sign(content()))
	v.Version, v.Posted = 7, true
	require.Equal(t, 1, sign(content()), "the state of the record is not what was signed")

	renamed := content()
	renamed.Names[v.VehicleID.String()] = "Polo"
	require.Equal(t, 2, sign(renamed))
	v.Mileage++
	require.Equal(t, 3, sign(content()))
	replaced := content()
	replaced.Files[0].SHA256 = "bb"
	require.Equal(t, 4, sign(replaced))

	require.Error(t, inspection.Editable(v))
	keep := inspection.KeepSigned(store)
	kept, err := keep(t.Context(), v, []id.ID{photo, scan})
	require.NoError(t, err)
	require.Len(t, kept, 2)
	v.Posted = false
	require.NoError(t, inspection.Editable(v))
	kept, err = keep(t.Context(), v, []id.ID{photo, scan})
	require.NoError(t, err)
	require.Contains(t, kept, photo)
	require.NotContains(t, kept, scan)
}
