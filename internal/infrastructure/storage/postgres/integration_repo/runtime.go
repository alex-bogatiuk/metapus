// Package integration_repo coordinates account selection in a tenant database.
package integration_repo

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/integrations"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/catalog_repo"
)

// Runtime selects pool accounts under the provider rules of its catalog.
type Runtime struct {
	Now     func() time.Time
	catalog *integrations.Catalog
}

func NewRuntime(catalog *integrations.Catalog) *Runtime {
	if catalog == nil {
		panic("integration_repo.NewRuntime: catalog is required")
	}
	return &Runtime{Now: func() time.Time { return time.Now().UTC() }, catalog: catalog}
}

type candidate struct {
	account                     integrations.Account
	position                    int
	exhausted, throttled, probe *time.Time
	stateManualVersion          int64
	invalidVersion              int
	invalidSlots                []string
}

func (r *Runtime) Select(ctx context.Context, poolID id.ID, slot string, provider integrations.Provider) (integrations.Selection, error) {
	definition, slot, err := r.definition(provider, slot)
	if err != nil {
		return integrations.Selection{}, err
	}
	var out integrations.Selection
	tm := postgres.MustGetTxManager(ctx)
	err = tm.RunInTransaction(ctx, func(ctx context.Context) error {
		q := tm.GetQuerier(ctx)
		poolVersion, err := loadPool(ctx, q, poolID, provider)
		if err != nil {
			return err
		}
		if _, err := q.Exec(ctx, `INSERT INTO sys_integration_pool_state(pool_id) VALUES($1) ON CONFLICT DO NOTHING`, poolID); err != nil {
			return fmt.Errorf("initialize pool selection: %w", err)
		}
		// Short pool-local serialization. No network operation is performed here.
		var current *id.ID
		var pos int
		var selectionVersion int64
		if err := q.QueryRow(ctx, `SELECT account_id,position,selection_version FROM sys_integration_pool_state WHERE pool_id=$1 FOR UPDATE`, poolID).Scan(&current, &pos, &selectionVersion); err != nil {
			return fmt.Errorf("lock pool selection: %w", err)
		}
		candidates, err := loadCandidates(ctx, q, poolID, provider)
		if err != nil {
			return err
		}
		now := r.Now()
		p, err := pick(definition, candidates, startIndex(candidates, current, pos), slot, now, func(a integrations.Account) (bool, error) {
			tag, err := q.Exec(ctx, `UPDATE sys_integration_account_state SET probe_lease_until=$2 WHERE account_id=$1 AND (probe_lease_until IS NULL OR probe_lease_until<=$3)`, a.ID, now.Add(30*time.Second), now)
			if err != nil {
				return false, err
			}
			return tag.RowsAffected() > 0, nil
		})
		if err != nil {
			return err
		}
		c, a := p.candidate, p.candidate.account
		if current == nil || *current != a.ID || pos != c.position {
			selectionVersion++
			if _, err := q.Exec(ctx, `UPDATE sys_integration_pool_state SET account_id=$2,position=$3,selection_version=$4,reason='account_selected',updated_at=$5 WHERE pool_id=$1`, poolID, a.ID, c.position, selectionVersion, now); err != nil {
				return err
			}
		}
		out = integrations.Selection{ExhaustionRecheck: definition.ExhaustionRecheck, PoolID: poolID, AccountID: a.ID, AccountName: a.Name, Provider: provider, PoolVersion: poolVersion, AccountVersion: a.Version, CredentialsVersion: a.CredentialsVersion, SelectionVersion: selectionVersion, PeriodStart: p.begin, PeriodEnd: p.end, Slot: slot, Key: p.secret, Recovery: c.exhausted != nil && !definition.ManualPeriod(), CredentialsExpiresAt: a.CredentialsExpiresAt, ManualPeriodVersion: a.ManualPeriodVersion}
		return nil
	})
	return out, err
}

// Available reports whether Select would find an account of the pool now. It
// writes nothing: the pool's cursor stays put and no recovery probe lease is
// taken, so a caller that needs no request can check the pool without keeping
// the next request from its account. A recovering account whose probe lease is
// free counts as available. Errors are those of Select.
func (r *Runtime) Available(ctx context.Context, poolID id.ID, slot string, provider integrations.Provider) error {
	definition, slot, err := r.definition(provider, slot)
	if err != nil {
		return err
	}
	// One snapshot for the pool, its cursor and its accounts: a concurrent save
	// that changes several of them is seen whole or not at all.
	opts := postgres.DefaultTxOptions()
	opts.IsolationLevel, opts.AccessMode = pgx.RepeatableRead, pgx.ReadOnly
	tm := postgres.MustGetTxManager(ctx)
	return tm.RunInTransactionWithOptions(ctx, opts, func(ctx context.Context) error {
		q := tm.GetQuerier(ctx)
		if _, err := loadPool(ctx, q, poolID, provider); err != nil {
			return err
		}
		// Without a state row Select starts from the column default: no account, position -1.
		var current *id.ID
		pos := -1
		if err := q.QueryRow(ctx, `SELECT account_id,position FROM sys_integration_pool_state WHERE pool_id=$1`, poolID).Scan(&current, &pos); err != nil && err != pgx.ErrNoRows {
			return fmt.Errorf("read pool selection: %w", err)
		}
		candidates, err := loadCandidates(ctx, q, poolID, provider)
		if err != nil {
			return err
		}
		_, err = pick(definition, candidates, startIndex(candidates, current, pos), slot, r.Now(), nil)
		return err
	})
}

func (r *Runtime) definition(provider integrations.Provider, slot string) (integrations.ProviderDefinition, string, error) {
	definition, err := r.catalog.Require(provider)
	if err != nil {
		return definition, "", err
	}
	if definition.PoolSelectionDenied != "" {
		return definition, "", apperror.NewValidation(definition.PoolSelectionDenied)
	}
	if slot == "" {
		slot = "default"
	}
	return definition, slot, nil
}

func loadPool(ctx context.Context, q postgres.Querier, poolID id.ID, provider integrations.Provider) (int, error) {
	var actual integrations.Provider
	var version int
	if err := q.QueryRow(ctx, `SELECT provider,version FROM cat_integration_pools WHERE id=$1 AND is_active AND NOT deletion_mark AND _deleted_at IS NULL`, poolID).Scan(&actual, &version); err != nil {
		if err == pgx.ErrNoRows {
			return 0, apperror.NewValidation("Пул интеграции отсутствует или отключён")
		}
		return 0, fmt.Errorf("load integration pool: %w", err)
	}
	if actual != provider {
		return 0, apperror.NewValidation("Провайдер пула не соответствует подключению")
	}
	return version, nil
}

func loadCandidates(ctx context.Context, q postgres.Querier, poolID id.ID, provider integrations.Provider) ([]candidate, error) {
	rows, err := q.Query(ctx, `SELECT a.id,a.name,a.provider,a.version,a.credentials_enc,a.credentials_version,a.reset_day,a.reset_timezone,a.credentials_expires_at,a.manual_period_started_at,a.manual_period_version,COALESCE(s.manual_period_version,0),m.position,s.exhausted_until,s.throttled_until,s.probe_lease_until,COALESCE(s.invalid_credentials_version,-1),COALESCE(s.invalid_slots,'{}'::text[]) FROM sys_integration_pool_accounts m JOIN cat_integration_accounts a ON a.id=m.account_id LEFT JOIN sys_integration_account_state s ON s.account_id=a.id WHERE m.pool_id=$1 AND a.provider=$2 AND a.is_active AND NOT a.deletion_mark AND a._deleted_at IS NULL ORDER BY m.position`, poolID, provider)
	if err != nil {
		return nil, fmt.Errorf("load available integration accounts: %w", err)
	}
	defer rows.Close()
	candidates := make([]candidate, 0, 8)
	for rows.Next() {
		var c candidate
		if err := rows.Scan(&c.account.ID, &c.account.Name, &c.account.Provider, &c.account.Version, &c.account.CredentialsEnc, &c.account.CredentialsVersion, &c.account.ResetDay, &c.account.ResetTimezone, &c.account.CredentialsExpiresAt, &c.account.ManualPeriodStartedAt, &c.account.ManualPeriodVersion, &c.stateManualVersion, &c.position, &c.exhausted, &c.throttled, &c.probe, &c.invalidVersion, &c.invalidSlots); err != nil {
			return nil, fmt.Errorf("scan integration account: %w", err)
		}
		candidates = append(candidates, c)
	}
	return candidates, rows.Err()
}

// startIndex keeps the current account while healthy; otherwise selection
// continues after its position.
func startIndex(candidates []candidate, current *id.ID, pos int) int {
	start := 0
	for i, c := range candidates {
		if c.position > pos {
			start = i
			break
		}
	}
	if current != nil {
		for i, c := range candidates {
			if c.account.ID == *current {
				start = i
				break
			}
		}
	}
	return start
}

type picked struct {
	candidate  candidate
	secret     string
	begin, end time.Time
}

// pick returns the first usable account from start onwards. claimProbe takes the
// recovery probe lease of an account whose exhaustion has ended; nil only reads
// it, so a free lease counts as usable. With no usable account the error is a
// *integrations.PoolUnavailableError.
func pick(definition integrations.ProviderDefinition, candidates []candidate, start int, slot string, now time.Time, claimProbe func(integrations.Account) (bool, error)) (picked, error) {
	var unavailable integrations.PoolUnavailableError
	exhaustedCount, expiredCount, missingKeyCount := 0, 0, 0
	noteRetry := func(at time.Time) {
		if at.After(now) && (unavailable.RetryAt.IsZero() || at.Before(unavailable.RetryAt)) {
			unavailable.RetryAt = at
		}
	}
	for n := 0; n < len(candidates); n++ {
		c := candidates[(start+n)%len(candidates)]
		a := c.account
		if definition.ManualPeriod() {
			if a.Expired(definition, now) {
				expiredCount++
				continue
			}
			if c.stateManualVersion != a.ManualPeriodVersion {
				c.exhausted, c.throttled, c.probe = nil, nil, nil
				c.invalidVersion = -1
				c.invalidSlots = nil
			}
		}
		if c.exhausted != nil && (definition.ManualPeriod() || now.Before(*c.exhausted)) {
			exhaustedCount++
			if !definition.ManualPeriod() {
				noteRetry(*c.exhausted)
			}
			continue
		}
		if c.throttled != nil && now.Before(*c.throttled) {
			unavailable.Reason = integrations.Throttled
			noteRetry(*c.throttled)
			continue
		}
		if len(a.CredentialsEnc) == 0 {
			continue
		}
		invalid := false
		if c.invalidVersion == a.CredentialsVersion {
			for _, s := range c.invalidSlots {
				if s == slot {
					invalid = true
				}
			}
		}
		if invalid {
			continue
		}
		begin, end, err := quotaPeriod(definition, &a, now)
		if err != nil {
			return picked{}, err
		}

		credentials, err := catalog_repo.OpenCredentials(a.CredentialsEnc)
		if err != nil {
			return picked{}, err
		}
		secret, ok := credentials.Key(slot)
		if !ok {
			missingKeyCount++
			continue
		}
		if c.exhausted != nil && !now.Before(*c.exhausted) {
			if c.probe != nil && now.Before(*c.probe) {
				noteRetry(*c.probe)
				continue
			}
			if claimProbe != nil {
				claimed, err := claimProbe(a)
				if err != nil {
					return picked{}, err
				}
				if !claimed {
					continue
				}
			}
		}
		c.account = a
		return picked{candidate: c, secret: secret, begin: begin, end: end}, nil
	}
	if len(candidates) > 0 && expiredCount == len(candidates) {
		unavailable.Reason = integrations.Expired
	}
	if len(candidates) > 0 && exhaustedCount == len(candidates) {
		unavailable.Reason = integrations.Exhausted
	}
	if unavailable.Reason == "" && missingKeyCount > 0 {
		unavailable.Reason = integrations.KeyMissing
	}
	return picked{}, &unavailable
}

func (r *Runtime) Report(ctx context.Context, s integrations.Selection, f integrations.Failure, retry time.Time) error {
	if f != "" && f != integrations.Exhausted && f != integrations.Throttled && f != integrations.Unauthorized {
		return apperror.NewValidation("Неизвестное состояние аккаунта")
	}
	now := r.Now()
	if !now.Before(s.PeriodEnd) {
		return nil
	}
	if retry.IsZero() {
		retry = now.Add(5 * time.Second)
	}
	tm := postgres.MustGetTxManager(ctx)
	return tm.RunInTransaction(ctx, func(ctx context.Context) error {
		q := tm.GetQuerier(ctx)
		// Use the same pool -> account-state lock order as Select and manual commands.
		var locked int
		if err := q.QueryRow(ctx, `SELECT 1 FROM sys_integration_pool_state WHERE pool_id=$1 FOR UPDATE`, s.PoolID).Scan(&locked); err != nil {
			return fmt.Errorf("lock observed pool: %w", err)
		}
		var credentialVersion int
		var manualVersion int64
		var expires, start *time.Time
		if err := q.QueryRow(ctx, `SELECT credentials_version,manual_period_version,credentials_expires_at,manual_period_started_at FROM cat_integration_accounts WHERE id=$1 FOR SHARE`, s.AccountID).Scan(&credentialVersion, &manualVersion, &expires, &start); err != nil {
			return err
		}
		if credentialVersion != s.CredentialsVersion || manualVersion != s.ManualPeriodVersion {
			return nil
		}
		if manualVersion > 0 && (expires == nil || start == nil || !now.Before(*expires) || !s.PeriodEnd.Equal(*expires) || !s.PeriodStart.Equal(*start)) {
			return nil
		}
		var exhausted, throttled *time.Time
		invalid := -1
		slots := []string{}
		if f == integrations.Exhausted {
			until := s.PeriodEnd
			if delay := s.ExhaustionRecheck; delay > 0 && now.Add(delay).Before(until) {
				until = now.Add(delay)
			}
			exhausted = &until
		}
		if f == integrations.Throttled {
			throttled = &retry
		}
		if f == integrations.Unauthorized {
			invalid = s.CredentialsVersion
			slots = []string{s.Slot}
		}
		tag, err := q.Exec(ctx, `INSERT INTO sys_integration_account_state(account_id,period_start,period_end,exhausted_until,throttled_until,invalid_credentials_version,invalid_slots,last_error,manual_period_version)
 SELECT id,$2,$3,$4,$5,$6,$7,$8,$10 FROM cat_integration_accounts WHERE id=$1 AND credentials_version=$9 AND manual_period_version=$10
 ON CONFLICT(account_id) DO UPDATE SET
 period_start=EXCLUDED.period_start,period_end=EXCLUDED.period_end,
 exhausted_until=CASE WHEN sys_integration_account_state.manual_period_version<>EXCLUDED.manual_period_version THEN EXCLUDED.exhausted_until WHEN $8='' AND EXCLUDED.manual_period_version=0 THEN NULL WHEN EXCLUDED.exhausted_until IS NOT NULL THEN GREATEST(sys_integration_account_state.exhausted_until,EXCLUDED.exhausted_until) ELSE sys_integration_account_state.exhausted_until END,
 throttled_until=EXCLUDED.throttled_until,probe_lease_until=NULL,
 invalid_credentials_version=CASE WHEN sys_integration_account_state.manual_period_version<>EXCLUDED.manual_period_version THEN EXCLUDED.invalid_credentials_version WHEN $6>=0 THEN $6 ELSE sys_integration_account_state.invalid_credentials_version END,
 invalid_slots=CASE WHEN sys_integration_account_state.manual_period_version<>EXCLUDED.manual_period_version THEN EXCLUDED.invalid_slots WHEN $6>=0 THEN CASE WHEN sys_integration_account_state.invalid_credentials_version=$6 THEN ARRAY(SELECT DISTINCT unnest(sys_integration_account_state.invalid_slots||$7::text[])) ELSE $7 END ELSE sys_integration_account_state.invalid_slots END,
 last_error=$8,manual_period_version=EXCLUDED.manual_period_version,version=sys_integration_account_state.version+1,updated_at=NOW()
 WHERE sys_integration_account_state.manual_period_version<EXCLUDED.manual_period_version OR (sys_integration_account_state.manual_period_version=EXCLUDED.manual_period_version AND sys_integration_account_state.period_start<=EXCLUDED.period_start)`, s.AccountID, s.PeriodStart, s.PeriodEnd, exhausted, throttled, invalid, slots, string(f), s.CredentialsVersion, s.ManualPeriodVersion)
		if err != nil {
			return fmt.Errorf("record integration account result: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return nil
		}
		if f != "" {
			_, err = q.Exec(ctx, `UPDATE sys_integration_pool_state SET account_id=NULL,selection_version=selection_version+1,reason=$4,updated_at=NOW() WHERE pool_id=$1 AND account_id=$2 AND selection_version=$3`, s.PoolID, s.AccountID, s.SelectionVersion, string(f))
			if err != nil {
				return fmt.Errorf("advance integration pool: %w", err)
			}
		}
		return nil
	})
}
