// Package customer_order_automotive holds the «Автобизнес» fields of the
// base's customer order (configurations/trade/domain/documents/customer_order):
// the car the parts are ordered for, by its VIN and mileage. The shop picks
// parts by the VIN and finds the customer's orders by it.
//
// The VIN is a string for now: the vehicle catalog with its owner, model and
// mileage history comes with references in extensions. The order's movements
// stay the base's: the fields describe the order and move nothing.
package customer_order_automotive

import (
	"context"
	"strings"
	"unicode"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
)

// CustomerOrderAutomotive is the add-on's extension of a customer order,
// stored in doc_customer_orders__automotive one to one with
// doc_customer_orders.
type CustomerOrderAutomotive struct {
	// VIN is the car's identification number, normalized by NormalizeVIN;
	// empty for an order of parts without a car.
	VIN string `db:"vin" json:"vin" meta:"label:VIN"`
	// Mileage is the car's odometer reading in kilometres when ordered.
	Mileage int `db:"mileage" json:"mileage" meta:"label:Пробег (км)"`
}

// VINLength is the length of a VIN (ISO 3779).
const VINLength = 17

// Validate normalizes the VIN and checks it and the mileage: a VIN has 17
// letters and digits without I, O and Q, and a mileage is not negative.
func (e *CustomerOrderAutomotive) Validate(context.Context) error {
	e.VIN = NormalizeVIN(e.VIN)
	if e.VIN != "" && !IsVIN(e.VIN) {
		return apperror.NewValidation("VIN — 17 латинских букв и цифр без I, O и Q").WithDetail("field", "vin")
	}
	if e.Mileage < 0 {
		return apperror.NewValidation("Пробег не может быть отрицательным").WithDetail("field", "mileage")
	}
	return nil
}

// NormalizeVIN is a VIN as the shop stores and searches it: upper case,
// without spaces and "-".
func NormalizeVIN(vin string) string {
	return strings.ToUpper(strings.Map(func(r rune) rune {
		if r == '-' || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, vin))
}

// IsVIN reports whether a normalized VIN is well formed: 17 Latin capital
// letters and digits, without I, O and Q, which a VIN never holds.
func IsVIN(vin string) bool {
	if len(vin) != VINLength {
		return false
	}
	for _, r := range vin {
		switch {
		case r >= '0' && r <= '9':
		case r >= 'A' && r <= 'Z' && r != 'I' && r != 'O' && r != 'Q':
		default:
			return false
		}
	}
	return true
}
