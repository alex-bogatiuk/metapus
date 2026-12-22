package registers

import (
	"reflect"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// Empty reports whether a dimension or attribute holds nothing: no
// reference, no date or an empty string.
func Empty(value any) bool {
	switch v := value.(type) {
	case id.ID:
		return id.IsNil(v)
	case entity.TypedRef:
		return v.IsZero()
	case types.Date:
		return v.IsZero()
	}
	return reflect.ValueOf(value).IsZero()
}

// AppendStored appends the column values that keep value. Register columns
// are NOT NULL, because dimensions make up the primary key of balances and
// records, so an empty value is stored as one: the nil UUID, "" and, for a
// date, 0001-01-01. A composite reference takes two columns, its type and ID.
func AppendStored(values []any, value any) []any {
	switch v := value.(type) {
	case entity.TypedRef:
		return append(values, v.Type, v.ID)
	case types.Date:
		return append(values, StoredDate(v))
	}
	return append(values, value)
}

// StoredDate is the day as a register column keeps it. The empty date is the
// zero time, 0001-01-01, which types.Date reads back as no date.
func StoredDate(d types.Date) time.Time { return d.Start(time.UTC) }

// MovementValue is a filled value as the document's movements view shows it:
// a reference by its ID, to be named later, an enumeration value by its label.
func MovementValue(value any, enum []metadata.EnumValue) any {
	switch v := value.(type) {
	case entity.TypedRef:
		return entity.MovementRefValue{RefType: v.Type, RefID: v.ID.String(), ID: v.ID.String()}
	case id.ID:
		return entity.MovementRefValue{ID: v.String(), Name: v.String()}
	}
	return metadata.EnumLabelOf(enum, value)
}

// Unfilled refuses a movement or record of the register label whose
// dimension field, stored in column, is empty.
func Unfilled(label, field, column string) error {
	return apperror.NewValidation("«"+label+"»: не заполнено измерение «"+field+"»").WithDetail("field", column)
}
