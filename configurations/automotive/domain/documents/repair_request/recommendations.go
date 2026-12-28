package repair_request

import (
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// Link is a recommendation the request carries out: with a line of the
// estimate or, for one that names no item, with a whole reason.
type Link struct {
	Recommendation id.ID
	// Line is nil for a reason.
	Line *Line
}

// ItemID is nil for a reason.
func (l Link) ItemID() id.ID {
	if l.Line == nil {
		return id.Nil()
	}
	return l.Line.ItemID
}

// Links are the recommendations taken into the request, each of them once.
func (r *RepairRequest) Links() (map[id.ID]Link, error) {
	links := map[id.ID]Link{}
	add := func(l Link) error {
		if _, repeated := links[l.Recommendation]; repeated {
			return apperror.NewValidation("Рекомендация добавлена в заявку дважды")
		}
		links[l.Recommendation] = l
		return nil
	}
	for i := range r.Lines {
		l := &r.Lines[i]
		if l.RecommendationID == nil {
			continue
		}
		if err := add(Link{Recommendation: *l.RecommendationID, Line: l}); err != nil {
			return nil, err
		}
	}
	for _, v := range r.Reasons {
		if v.RecommendationID == nil {
			continue
		}
		if err := add(Link{Recommendation: *v.RecommendationID}); err != nil {
			return nil, err
		}
	}
	return links, nil
}
