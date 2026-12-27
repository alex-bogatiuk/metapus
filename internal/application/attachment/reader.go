package attachment

import (
	"context"
	"io"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

// Reader gives a configuration the files of the objects of one entity as their
// form shows them to the user of the context: it checks the same permission,
// record policies and field policy. Removed files are left out.
type Reader struct {
	files *Service
	// authorize checks the permission to read the entity, which the routes of
	// the files check before the service.
	authorize func(context.Context) error
}

func NewReader(files *Service, authorize func(context.Context) error) Reader {
	return Reader{files: files, authorize: authorize}
}

// List gives the files of an object in the order they were attached.
func (r Reader) List(ctx context.Context, object id.ID) ([]File, error) {
	if err := r.authorize(ctx); err != nil {
		return nil, err
	}
	list, err := r.files.List(ctx, object, false)
	return list.Files, err
}

// Open gives a file with its content. The content is read by parts, so a
// large file does not have to fit in the memory.
func (r Reader) Open(ctx context.Context, object, file id.ID) (File, io.Reader, error) {
	if err := r.authorize(ctx); err != nil {
		return File{}, nil, err
	}
	return r.files.Open(ctx, object, file, false)
}
