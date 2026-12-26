// Package line_codes names the lines of an order for as long as they exist
// (КодСтроки): lines move and change their numbers, the documents that fulfil
// an order refer to the code.
package line_codes

import (
	"context"
	"fmt"
)

// Source gives the next codes of a sequence of the tenant, so a code names a
// line of one order only; the configuration's storage implements it
// (infrastructure/storage/postgres/line_code_repo).
type Source interface {
	Next(ctx context.Context, n int) ([]int, error)
}

// Assign gives every line without a code the next one, all taken at once.
func Assign(ctx context.Context, source Source, codes []*int) error {
	var empty []*int
	for _, code := range codes {
		if *code == 0 {
			empty = append(empty, code)
		}
	}
	if len(empty) == 0 {
		return nil
	}
	next, err := source.Next(ctx, len(empty))
	if err != nil {
		return err
	}
	if len(next) != len(empty) {
		return fmt.Errorf("took %d line codes for %d lines", len(next), len(empty))
	}
	for i, code := range empty {
		*code = next[i]
	}
	return nil
}
