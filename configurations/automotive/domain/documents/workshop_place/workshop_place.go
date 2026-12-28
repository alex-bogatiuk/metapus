// Package workshop_place records where in the car service the goods issued to
// the workshop went, and where they were returned from.
//
// The place is kept with the document: the work order may move to another
// workshop or bay later, and what was handed over before stays where it was.
package workshop_place

import (
	"context"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/documents/work_order_automotive"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/documents/work_order"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/workshop"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

// Place extends an issue to the workshop and a return from it. It is empty when
// the work order had none.
type Place struct {
	DepartmentID *id.ID `db:"department_id" json:"departmentId,omitempty" meta:"label:Подразделение,ref:department,copy:false,option:auto_service"`
	WorkshopID   *id.ID `db:"workshop_id" json:"workshopId,omitempty" meta:"label:Цех,ref:workshop,ownedBy:departmentId,copy:false,option:auto_service"`
	ServiceBayID *id.ID `db:"service_bay_id" json:"serviceBayId,omitempty" meta:"label:Пост,ref:service_bay,ownedBy:workshopId,copy:false,option:auto_service"`
}

// Of is the place of a visit.
func Of(visit work_order_automotive.Reception) Place {
	return Place{DepartmentID: visit.DepartmentID, WorkshopID: visit.WorkshopID, ServiceBayID: visit.ServiceBayID}
}

// Validate checks that the place is named from the department down.
func (p *Place) Validate(context.Context) error {
	return work_order_automotive.CheckPlaceChain(p.DepartmentID, p.WorkshopID, p.ServiceBayID)
}

func (p Place) equal(other Place) bool {
	same := func(a, b *id.ID) bool { return a == b || a != nil && b != nil && *a == *b }
	return same(p.DepartmentID, other.DepartmentID) && same(p.WorkshopID, other.WorkshopID) && same(p.ServiceBayID, other.ServiceBayID)
}

// Reader reads places in the document's transaction.
type Reader interface {
	// CheckPlace refuses a place that is marked for deletion, belongs to
	// another one or is out of the user's sight.
	CheckPlace(ctx context.Context, department, workshop, bay *id.ID) error
	// PlaceOf is where the work order is served, empty for a user who may not
	// see it.
	PlaceOf(ctx context.Context, workOrder id.ID) (Place, error)
	// StoredPlace is the place written in the table for the document; false when
	// the document is new.
	StoredPlace(ctx context.Context, table string, document id.ID) (Place, bool, error)
}

// Document is an issue or a return.
type Document interface {
	workshop.Document
	GetID() id.ID
}

// BeforeWrite gives a new document without a place the place of its work order
// and checks a place that is new or changed. An unchanged one is left as it is:
// the workshop may have been closed since.
func BeforeWrite[PT Document](s Reader, table func() string, hold func(context.Context) (bool, error)) func(context.Context, PT, *Place) error {
	return func(ctx context.Context, doc PT, p *Place) error {
		stored, exists, err := s.StoredPlace(ctx, table(), doc.GetID())
		if err != nil || p.equal(stored) && (exists || !p.equal(Place{})) {
			return err
		}
		on, err := hold(ctx)
		if err != nil {
			return err
		}
		if p.equal(Place{}) {
			if order := doc.Operation().WorkOrder; on && !exists && order != nil {
				*p, err = s.PlaceOf(ctx, *order)
			}
			return err
		}
		if !on {
			return apperror.NewValidation("Чтобы указать цех или пост, включите автосервис")
		}
		return s.CheckPlace(ctx, p.DepartmentID, p.WorkshopID, p.ServiceBayID)
	}
}

// Drafts puts the place of the work order into an issue or a return entered on
// the basis of it, after the base has completed the draft.
type Drafts struct {
	Next  workshop.DraftCompleter
	Visit func(*work_order.WorkOrder) work_order_automotive.Reception
	// Place is the document's place, nil for a document that has none.
	Place func(workshop.Document) *Place
}

// CompleteDraft implements workshop.DraftCompleter.
func (d Drafts) CompleteDraft(ctx context.Context, order *work_order.WorkOrder, doc workshop.Document) error {
	if err := d.Next.CompleteDraft(ctx, order, doc); err != nil {
		return err
	}
	if place := d.Place(doc); place != nil {
		*place = Of(d.Visit(order))
	}
	return nil
}
