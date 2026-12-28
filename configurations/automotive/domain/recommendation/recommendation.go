// Package recommendation tells what has become of the work suggested for a car.
// The state is never entered: it follows from the documents that suggested the
// work, offered it to the client and did it, so a cancelled document gives the
// recommendation back by itself.
package recommendation

import (
	"slices"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/choice"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type State string

const (
	// Actual work waits to be offered, again after a partial or cancelled one.
	Actual State = "actual"
	// Offered work is in the estimate of a request and has no answer yet.
	Offered State = "offered"
	// Agreed work is approved by the client but its work order is not closed.
	Agreed State = "agreed"
	Done   State = "done"
	// Declined work was refused, with a reason.
	Declined State = "declined"
	// Withdrawn is written to the history only: no document suggests the work any more.
	Withdrawn State = "withdrawn"
)

var States = choice.List[State]{
	{Value: Actual, Label: "Актуальна"}, {Value: Offered, Label: "Предложена"}, {Value: Agreed, Label: "Согласована"},
	{Value: Done, Label: "Выполнена"}, {Value: Declined, Label: "Отказ клиента"}, {Value: Withdrawn, Label: "Снята"},
}

// Open states are the ones the workshop still has something to do about.
var Open = []State{Actual, Offered, Agreed}

// Live tells whether a request or a work order is busy with the work now.
func (s State) Live() bool { return s == Offered || s == Agreed }

// Offerable tells whether the work can be put into a request.
func (s State) Offerable() bool { return s == Actual || s == Declined }

// Content is what is suggested: an item, a typical reason, a text.
type Content struct {
	ItemID, ReasonID id.ID
	Description      string
	Quantity         types.Quantity
	Urgent           bool
}

// Same tells whether another document suggests the same work once more. Two
// texts for one item are two recommendations, an item without a text matches any.
func (c Content) Same(other Content) bool {
	a, b := plain(c.Description), plain(other.Description)
	if !id.IsNil(c.ItemID) || !id.IsNil(other.ItemID) {
		return c.ItemID == other.ItemID && (a == b || a == "" || b == "")
	}
	return c.ReasonID == other.ReasonID && a == b
}

func plain(text string) string {
	text = strings.ReplaceAll(strings.ToLower(text), "ё", "е")
	return strings.TrimRight(strings.Join(strings.Fields(text), " "), ".!")
}

// Fact is one thing a document or an employee says about the work. An Actual
// fact is a suggestion, a deferral or a return to the actual ones.
type Fact struct {
	State    State
	Quantity types.Quantity // of Done
	// Whole work fulfils the recommendation whatever its quantity is.
	Whole           bool
	At              time.Time // of Actual and Declined
	Document        entity.TypedRef
	RefusalReasonID id.ID
	Comment         string
}

type Outcome struct {
	State State
	// Done is how much is performed, also when the rest is still actual.
	Done            types.Quantity
	Document        entity.TypedRef
	RefusalReasonID id.ID
	Comment         string
}

// Evaluate weighs the facts: performed work first, then the documents that are
// busy with the rest of it, then the last word between a refusal and a renewal.
func Evaluate(quantity types.Quantity, facts []Fact) Outcome {
	var done, agreed, offered, last *Fact
	var performed types.Quantity
	whole := false
	for i := range facts {
		f := &facts[i]
		switch f.State {
		case Done:
			done = f
			performed += f.Quantity
			whole = whole || f.Whole || quantity <= 0
		case Agreed:
			agreed = f
		case Offered:
			offered = f
		case Actual, Declined:
			if last == nil || f.At.After(last.At) {
				last = f
			}
		}
	}
	if whole && quantity > 0 {
		performed = quantity
	}
	out := Outcome{State: Actual, Done: performed}
	switch {
	case done != nil && quantity > 0 && performed >= quantity:
		out.State, out.Document = Done, done.Document
	case agreed != nil:
		out.State, out.Document = Agreed, agreed.Document
	case offered != nil:
		out.State, out.Document = Offered, offered.Document
	case whole:
		out.State, out.Document = Done, done.Document
	case last != nil && last.State == Declined:
		out.State, out.Document, out.RefusalReasonID, out.Comment = Declined, last.Document, last.RefusalReasonID, last.Comment
	case done != nil:
		out.Document = done.Document
	}
	return out
}

// Car is how a document names the car. A VIN may come before the car's card.
type Car struct {
	VehicleID id.ID
	VIN       string
}

func (c Car) Known() bool { return !id.IsNil(c.VehicleID) || c.VIN != "" }

// Same tells whether two documents speak of one car. The card decides when both
// name one: its VIN may have been corrected since.
func (c Car) Same(other Car) bool {
	if !id.IsNil(c.VehicleID) && !id.IsNil(other.VehicleID) {
		return c.VehicleID == other.VehicleID
	}
	return c.VIN != "" && c.VIN == other.VIN
}

// Selection is the state filter of the list.
type Selection string

const (
	SelectOpen Selection = "open"
	SelectAll  Selection = "all"
)

var Selections = choice.List[Selection]{
	{Value: SelectOpen, Label: "Не закрытые"}, {Value: Selection(Actual), Label: "Актуальные"}, {Value: Selection(Offered), Label: "Предложенные"},
	{Value: Selection(Agreed), Label: "Согласованные"}, {Value: Selection(Done), Label: "Выполненные"}, {Value: Selection(Declined), Label: "С отказом клиента"},
	{Value: SelectAll, Label: "Все"},
}

// States are the states the filter lets through.
func (s Selection) States() []State {
	switch s {
	case "", SelectOpen:
		return slices.Clone(Open)
	case SelectAll:
		return []State{Actual, Offered, Agreed, Done, Declined}
	}
	return []State{State(s)}
}

// Origin is the kind of document that has suggested the work first.
type Origin string

var Origins = choice.List[Origin]{
	{Value: "CustomerOrder", Label: "Заказ клиента"}, {Value: "WorkOrder", Label: "Заказ-наряд"},
	{Value: "RepairRequest", Label: "Заявка на ремонт"}, {Value: "VehicleInspection", Label: "Акт осмотра"},
}
