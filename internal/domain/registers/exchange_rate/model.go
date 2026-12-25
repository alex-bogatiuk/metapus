// Package exchange_rate owns immutable price observations and valuation rules.
package exchange_rate

import (
	"context"
	"math/big"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
)

const (
	FetchInterval      = 5 * time.Minute
	MaxAge             = 15 * time.Minute
	LeaseDuration      = 120 * time.Second
	LeaseRenewInterval = 30 * time.Second
)

// RegisterKey names the register in metadata, permissions and security
// profiles; Table keeps its records.
const (
	RegisterKey = "exchange_rate"
	Table       = "reg_exchange_rates"
)

// Record is a record of the register as it is stored. Metadata, field
// policies and read rules name its fields; pages read the wider Quote.
type Record struct {
	ID                id.ID           `db:"id" json:"id" meta:"type:id"`
	CurrencyID        id.ID           `db:"currency_id" json:"currencyId" meta:"label:Валюта,ref:currency"`
	BaseCurrencyID    id.ID           `db:"base_currency_id" json:"baseCurrencyId" meta:"label:Базовая валюта,ref:currency"`
	RateSourceID      id.ID           `db:"rate_source_id" json:"rateSourceId" meta:"label:Источник,ref:rate_source"`
	Rate              decimal.Decimal `db:"rate" json:"rate" meta:"label:Курс"`
	Multiplier        int             `db:"multiplier" json:"multiplier" meta:"label:Кратность"`
	ProviderUpdatedAt time.Time       `db:"provider_updated_at" json:"providerUpdatedAt" meta:"label:Курс на"`
	ReceivedAt        time.Time       `db:"received_at" json:"receivedAt" meta:"label:Получен"`
	RecordedAt        time.Time       `db:"recorded_at" json:"recordedAt" meta:"label:Записан"`
	Version           int             `db:"version" json:"version" meta:"label:Версия"`
	MappingVersion    int             `db:"mapping_version" json:"mappingVersion" meta:"label:Версия соответствия"`
	FeedAttemptID     id.ID           `db:"feed_attempt_id" json:"feedAttemptId" meta:"label:Попытка импорта,type:id"`
}

// GetID identifies the record for reads by ID.
func (r Record) GetID() id.ID { return r.ID }

type CurrencyRef struct {
	ID            id.ID  `json:"id"`
	Code          string `json:"code"`
	Name          string `json:"name"`
	DecimalPlaces int    `json:"decimalPlaces"`
}

type SourceRef struct {
	ID         id.ID  `json:"id"`
	Code       string `json:"code"`
	Name       string `json:"name"`
	SourceType string `json:"sourceType"`
}

// Quote is a record with its references resolved. A stored quote has every
// field; a response leaves out those a security profile hides (Restrict), so a
// hidden rate never reads as zero.
type Quote struct {
	ID                id.ID           `json:"id"`
	Currency          CurrencyRef     `json:"currency,omitzero"`
	BaseCurrency      CurrencyRef     `json:"baseCurrency,omitzero"`
	Source            SourceRef       `json:"source,omitzero"`
	Rate              decimal.Decimal `json:"rate,omitzero"`
	Multiplier        int             `json:"multiplier,omitzero"`
	ProviderUpdatedAt time.Time       `json:"providerUpdatedAt,omitzero"`
	ReceivedAt        time.Time       `json:"receivedAt,omitzero"`
	RecordedAt        time.Time       `json:"recordedAt,omitzero"`
	Version           int             `json:"version,omitzero"`
	MappingVersion    int             `json:"mappingVersion,omitzero"`
	FeedAttemptID     id.ID           `json:"feedAttemptId,omitzero"`
}

// Restrict returns the quote with only the fields of the Record that allowed
// names, by their JSON names.
func (q Quote) Restrict(allowed func(field string) bool) Quote {
	out := Quote{ID: q.ID}
	if allowed("currencyId") {
		out.Currency = q.Currency
	}
	if allowed("baseCurrencyId") {
		out.BaseCurrency = q.BaseCurrency
	}
	if allowed("rateSourceId") {
		out.Source = q.Source
	}
	if allowed("rate") {
		out.Rate = q.Rate
	}
	if allowed("multiplier") {
		out.Multiplier = q.Multiplier
	}
	if allowed("providerUpdatedAt") {
		out.ProviderUpdatedAt = q.ProviderUpdatedAt
	}
	if allowed("receivedAt") {
		out.ReceivedAt = q.ReceivedAt
	}
	if allowed("recordedAt") {
		out.RecordedAt = q.RecordedAt
	}
	if allowed("version") {
		out.Version = q.Version
	}
	if allowed("mappingVersion") {
		out.MappingVersion = q.MappingVersion
	}
	if allowed("feedAttemptId") {
		out.FeedAttemptID = q.FeedAttemptID
	}
	return out
}

// ValidatePrice rejects values PostgreSQL NUMERIC(38,18) would round or overflow.
func ValidatePrice(rate decimal.Decimal, multiplier int) error {
	if !rate.IsPositive() || multiplier < 1 || int64(multiplier) > 2147483647 {
		return apperror.NewValidation("Курс и кратность должны быть больше нуля")
	}
	digits := rate.Coefficient().String()
	trailing := len(digits) - len(strings.TrimRight(digits, "0"))
	if int64(len(digits))+int64(rate.Exponent()) > 20 || int64(rate.Exponent())+int64(trailing) < -18 {
		return apperror.NewBusinessRule("RATE_PRECISION_EXCEEDED", "Допустимо до 20 цифр до запятой и 18 после неё")
	}
	return nil
}

// ConvertExact never rounds before a valuation bucket has been aggregated.
func ConvertExact(amount, rate decimal.Decimal, multiplier int) *big.Rat {
	return new(big.Rat).Quo(new(big.Rat).Mul(amount.Rat(), rate.Rat()), big.NewRat(int64(multiplier), 1))
}

// RoundAmount uses half away from zero, including for negative values.
func RoundAmount(value *big.Rat, places int) string {
	return decimal.NewFromBigInt(roundScaled(value, places), -int32(places)).StringFixed(int32(places))
}

// RoundMinorUnits uses the same rounding as RoundAmount, with a checked
// int64 boundary for stored register amounts.
func RoundMinorUnits(value *big.Rat, places int) (types.MinorUnits, error) {
	if places < 0 || places > 18 {
		return 0, apperror.NewValidation("Недопустимая точность валюты")
	}
	scaled := roundScaled(value, places)
	if !scaled.IsInt64() {
		return 0, apperror.NewValidation("Сумма в валюте учёта выходит за допустимые пределы")
	}
	return types.MinorUnits(scaled.Int64()), nil
}

func roundScaled(value *big.Rat, places int) *big.Int {
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(places)), nil)
	n := new(big.Int).Mul(value.Num(), scale)
	sign := n.Sign()
	n.Abs(n)
	q, r := new(big.Int), new(big.Int)
	q.QuoRem(n, value.Denom(), r)
	if r.Lsh(r, 1).Cmp(value.Denom()) >= 0 {
		q.Add(q, big.NewInt(1))
	}
	if sign < 0 {
		q.Neg(q)
	}
	return q
}

type Mapping struct {
	Currency     CurrencyRef `json:"currency"`
	BaseCurrency CurrencyRef `json:"baseCurrency"`
	SourceID     id.ID       `json:"sourceId"`
	ExternalID   string      `json:"externalId"`
	IsActive     bool        `json:"isActive"`
	Version      int         `json:"version"`
}

type Configuration struct {
	IntegrationPoolID *id.ID      `json:"-"`
	BaseCurrency      CurrencyRef `json:"baseCurrency"`
	Source            *SourceRef  `json:"source"`
	SourceActive      bool        `json:"sourceActive"`
	SourceVersion     int         `json:"-"`
	SettingsVersion   int         `json:"-"`
	RateLimitRPM      int         `json:"-"`
}

type Candidate struct {
	Currency CurrencyRef
	Mapping  *Mapping
	Quote    *Quote
}

type Status string

const (
	StatusFresh    Status = "fresh"
	StatusStale    Status = "stale"
	StatusMissing  Status = "missing"
	StatusDisabled Status = "disabled"
	StatusIdentity Status = "identity"
)

type Resolution struct {
	Currency       *CurrencyRef `json:"currency"`
	BaseCurrency   CurrencyRef  `json:"baseCurrency"`
	Status         Status       `json:"status"`
	Reason         string       `json:"reason"`
	SelectedQuote  *Quote       `json:"selectedQuote"`
	LastKnownQuote *Quote       `json:"lastKnownQuote"`
	EvaluatedAt    time.Time    `json:"evaluatedAt"`
	FreshUntil     *time.Time   `json:"freshUntil"`
}

func Resolve(candidate Candidate, cfg Configuration, at time.Time) Resolution {
	currency := candidate.Currency
	r := Resolution{Currency: &currency, BaseCurrency: cfg.BaseCurrency, Status: StatusMissing,
		Reason: "no_quote", LastKnownQuote: candidate.Quote, EvaluatedAt: at}
	if currency.ID == cfg.BaseCurrency.ID {
		r.Status, r.Reason = StatusIdentity, "same_currency"
		return r
	}
	if cfg.Source == nil {
		r.Reason = "source_not_configured"
		return r
	}
	if !cfg.SourceActive {
		r.Status, r.Reason = StatusDisabled, "source_disabled"
		return r
	}
	if candidate.Mapping == nil {
		r.Reason = "mapping_missing"
		return r
	}
	if !candidate.Mapping.IsActive {
		r.Status, r.Reason = StatusDisabled, "mapping_disabled"
		return r
	}
	q := candidate.Quote
	if q == nil {
		return r
	}
	if q.MappingVersion != candidate.Mapping.Version {
		r.Reason = "mapping_changed"
		return r
	}
	if q.ProviderUpdatedAt.After(at) {
		r.Reason = "quote_not_effective"
		return r
	}
	until := q.ProviderUpdatedAt.Add(MaxAge)
	r.FreshUntil = &until
	if !at.Before(until) {
		r.Status, r.Reason = StatusStale, "quote_stale"
		return r
	}
	r.Status, r.Reason, r.SelectedQuote = StatusFresh, "selected", q
	return r
}

type Snapshot func(context.Context, func(context.Context) error) error

type Repository interface {
	LoadConfiguration(context.Context) (Configuration, error)
	Candidates(context.Context, Configuration, []id.ID, time.Time) ([]Candidate, error)
}

type Service struct{ repo Repository }

func NewService(repo Repository) *Service { return &Service{repo: repo} }
func (s *Service) Configuration(ctx context.Context) (Configuration, error) {
	return s.repo.LoadConfiguration(ctx)
}
func (s *Service) ResolveBatch(ctx context.Context, cfg Configuration, currencies []id.ID, at time.Time) (map[id.ID]Resolution, error) {
	unique := make([]id.ID, 0, len(currencies))
	seen := make(map[id.ID]bool, len(currencies))
	for _, c := range currencies {
		if !id.IsNil(c) && !seen[c] {
			seen[c] = true
			unique = append(unique, c)
		}
	}
	out := make(map[id.ID]Resolution, len(unique))
	if len(unique) == 0 {
		return out, nil
	}
	candidates, err := s.repo.Candidates(ctx, cfg, unique, at)
	if err != nil {
		return nil, err
	}
	for _, c := range candidates {
		out[c.Currency.ID] = Resolve(c, cfg, at)
	}
	return out, nil
}
