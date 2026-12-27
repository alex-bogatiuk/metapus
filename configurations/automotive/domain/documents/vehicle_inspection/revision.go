package vehicle_inspection

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
)

// Content is everything a printed act shows. It is stored with every
// signature, so the act prints as it was signed after its references, its
// lines and its files have changed.
type Content struct {
	Act VehicleInspection `json:"act"`
	// Names are the references of the act by their ID.
	Names map[string]string `json:"names"`
	Plate string            `json:"plate"`
	VIN   string            `json:"vin"`
	Files []File            `json:"files"`
}

// File is a file of the act at the time of the signature. The hash proves that
// what is printed is what was signed.
type File struct {
	ID        id.ID  `json:"id"`
	Name      string `json:"name"`
	MediaType string `json:"mediaType"`
	SHA256    string `json:"sha256"`
}

// Revision is a signed state of the act. Cancelling the posting keeps it: the
// next signature makes another.
type Revision struct {
	Number   int
	SignedAt time.Time
	SignedBy id.ID
	Content  Content
	// Digest is the hash of the content.
	Digest string
}

// Code is printed on the act and tells which revision a sheet of paper is.
func (r Revision) Code() string { return strings.ToUpper(r.Digest[:8]) }

func (c Content) Name(key id.ID) string { return c.Names[key.String()] }

// seal gives the content its stored form and its hash.
func (c Content) seal() ([]byte, string, error) {
	// What the storage and the posting change is not a part of what was signed.
	c.Act.Version, c.Act.Revision, c.Act.Posted, c.Act.PostedVersion = 0, 0, false, 0
	c.Act.CreatedAt, c.Act.UpdatedAt = time.Time{}, time.Time{}
	c.Act.UpdatedBy = c.Act.CreatedBy
	c.Act.Date = c.Act.Date.UTC().Truncate(time.Microsecond) // as it is stored
	data, err := json.MarshalDeterministic(c)
	if err != nil {
		return nil, "", fmt.Errorf("write the content of an inspection: %w", err)
	}
	sum := sha256.Sum256(data)
	return data, hex.EncodeToString(sum[:]), nil
}

type Revisions interface {
	// Last gives the last revision, nil before the first signature.
	Last(ctx context.Context, act id.ID) (*Revision, error)
	// Add stores a revision and its number in the act.
	Add(ctx context.Context, act id.ID, number int, by id.ID, digest string, content []byte, files []id.ID) error
	// Signed names those of the files that some revision holds.
	Signed(ctx context.Context, act id.ID, files []id.ID) ([]id.ID, error)
}

// Sign stores the content of a posted act as its next revision. Posting an act
// that has not changed since its last signature adds nothing.
func Sign(ctx context.Context, store Revisions, act *VehicleInspection, content Content, by id.ID) error {
	data, digest, err := content.seal()
	if err != nil {
		return err
	}
	last, err := store.Last(ctx, act.ID)
	if err != nil {
		return err
	}
	number := 1
	if last != nil {
		if last.Digest == digest {
			return nil
		}
		number = last.Number + 1
	}
	files := make([]id.ID, len(content.Files))
	for i, file := range content.Files {
		files[i] = file.ID
	}
	if err := store.Add(ctx, act.ID, number, by, digest, data, files); err != nil {
		return err
	}
	act.Revision = number
	return nil
}

// Editable refuses to change a signed act.
func Editable(stored *VehicleInspection) error {
	if stored.IsPosted() {
		return apperror.NewConflict("Акт подписан. Чтобы изменить его, отмените проведение и подпишите новую редакцию")
	}
	return nil
}

// KeepSigned names the files that cannot be removed: all of a signed act, and
// after its posting is cancelled those its revisions hold.
func KeepSigned(store Revisions) func(context.Context, *VehicleInspection, []id.ID) (map[id.ID]string, error) {
	return func(ctx context.Context, act *VehicleInspection, files []id.ID) (map[id.ID]string, error) {
		signed, err := store.Signed(ctx, act.ID, files)
		if err != nil {
			return nil, err
		}
		kept := make(map[id.ID]string, len(files))
		for _, file := range files {
			switch {
			case slices.Contains(signed, file):
				kept[file] = "Файл входит в подписанный акт. Удалить его нельзя"
			case act.IsPosted():
				kept[file] = "Акт подписан. Чтобы удалить файл, добавленный после подписания, отмените проведение"
			}
		}
		return kept, nil
	}
}
