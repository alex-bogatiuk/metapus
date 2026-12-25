package exchangerateapp

import (
	"context"
	"slices"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/application/readaccess"
	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	er "github.com/alex-bogatiuk/metapus/internal/domain/registers/exchange_rate"
)

// readableQuotes holds, for each record the user may read, the fields the
// user's security profile leaves. A record its rules deny is absent.
type readableQuotes map[id.ID]map[string]any

func readable(ctx context.Context, quotes []*er.Quote) (readableQuotes, error) {
	reads, err := authorizedReads(ctx)
	if err != nil {
		return nil, err
	}
	ids := make([]id.ID, len(quotes))
	for i, quote := range quotes {
		ids[i] = quote.ID
	}
	records, err := reads.ReadIDs(ctx, er.RegisterKey, ids)
	if err != nil {
		return nil, err
	}
	out := make(readableQuotes, len(records))
	for _, record := range records {
		out[record.ID] = record.Fields
	}
	return out, nil
}

// quote returns the quote as the user may see it, nil when the record is denied.
func (r readableQuotes) quote(quote *er.Quote) *er.Quote {
	if quote == nil {
		return nil
	}
	fields, ok := r[quote.ID]
	if !ok {
		return nil
	}
	restricted := quote.Restrict(func(field string) bool {
		_, allowed := fields[field]
		return allowed
	})
	return &restricted
}

// resolve evaluates a currency's rate for the user and reports whether it
// still has the requested status. A denied record, or one whose currencies are
// hidden while the row would name them, counts as missing. The status is
// evaluated before fields are hidden, and freshUntil goes with the time it is
// computed from.
func (r readableQuotes) resolve(row er.Candidate, cfg er.Configuration, at time.Time, status er.Status) (er.Resolution, bool) {
	shown := r.quote(row.Quote)
	if shown == nil || id.IsNil(shown.Currency.ID) || id.IsNil(shown.BaseCurrency.ID) {
		row.Quote, shown = nil, nil
	}
	resolution := er.Resolve(row, cfg, at)
	if resolution.SelectedQuote != nil {
		resolution.SelectedQuote = shown
	}
	if resolution.LastKnownQuote != nil {
		resolution.LastKnownQuote = shown
	}
	if shown != nil && shown.ProviderUpdatedAt.IsZero() {
		resolution.FreshUntil = nil
	}
	return resolution, status == "" || resolution.Status == status
}

// requireFields refuses a selection by fields the user's profile hides.
func requireFields(ctx context.Context, names ...string) error {
	reads, err := authorizedReads(ctx)
	if err != nil {
		return err
	}
	register, err := reads.Require(ctx, er.RegisterKey)
	if err != nil {
		return err
	}
	for _, field := range register.Fields {
		if slices.Contains(names, field.Name) && !readaccess.FieldAllowed(ctx, register, field) {
			return apperror.NewForbidden("Профиль безопасности скрывает поле, по которому выбираются курсы").WithDetail("field", field.Name)
		}
	}
	return nil
}

func authorizedReads(ctx context.Context) (*readaccess.Service, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, apperror.NewForbidden("authorized reads are unavailable")
	}
	return reads, nil
}
