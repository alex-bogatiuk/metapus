package item_barcode

import (
	"strings"
	"unicode"
)

// Format is what a code looks like.
type Format string

// The formats of a barcode. WrongCheck is a code as long as a GTIN whose last
// digit does not fit the others: a mistyped one, or a number of the shop's own.
const (
	EAN13      Format = "ean13"
	EAN8       Format = "ean8"
	UPCA       Format = "upca"
	GTIN14     Format = "gtin14"
	Other      Format = "other"
	WrongCheck Format = "wrong_check"
)

// gtinLength is what the GTINs are padded to for comparison.
const gtinLength = 14

// Clean is a code without the spaces and control characters a scanner or a
// copied text adds.
func Clean(code string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsControl(r) || !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, code)
}

// Key is the form codes are compared in: without spaces, in upper case and
// with its leading zeros. A GTIN is one number however long it is written, so
// a UPC-A read as an EAN-13 with a zero in front is still found.
func Key(code string) string {
	key := strings.ToUpper(Clean(code))
	switch FormatOf(key) {
	case EAN13, EAN8, UPCA, GTIN14:
		return strings.Repeat("0", gtinLength-len(key)) + key
	default:
		return key
	}
}

// FormatOf tells the format of a code by its length and check digit.
func FormatOf(code string) Format {
	code = Clean(code)
	if strings.ContainsFunc(code, func(r rune) bool { return r < '0' || r > '9' }) {
		return Other
	}
	var format Format
	switch len(code) {
	case 8:
		// Eight digits are as often a number of the shop's own.
		if checked(code) {
			return EAN8
		}
		return Other
	case 12:
		format = UPCA
	case 13:
		format = EAN13
	case 14:
		format = GTIN14
	default:
		return Other
	}
	if !checked(code) {
		return WrongCheck
	}
	return format
}

// checked tells whether the last digit is the GS1 check digit of the others.
func checked(digits string) bool {
	sum := 0
	for i := range digits {
		digit := int(digits[len(digits)-1-i] - '0')
		if i%2 == 1 {
			digit *= 3
		}
		sum += digit
	}
	return sum%10 == 0
}
