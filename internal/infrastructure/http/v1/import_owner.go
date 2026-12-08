package v1

import (
	"context"
	"strings"

	"github.com/Masterminds/squirrel"
	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

func (g *catalogOwnership) resolveImportOwner(ctx context.Context, key, text string, cache map[string]id.ID) (id.ID, error) {
	if !domain.HasCatalogPermission(ctx, key, "read") {
		return id.Nil(), domain.InvalidCatalogOwner()
	}
	if uid, err := id.Parse(text); err == nil {
		if id.IsNil(uid) {
			return uid, domain.InvalidCatalogOwner()
		}
		return uid, g.handlers[key].AuthorizeOwnerRead(ctx, uid, false)
	}

	cacheKey := "owner\x00" + key + "\x00" + strings.ToLower(text)
	if uid, ok := cache[cacheKey]; ok {
		return uid, g.handlers[key].AuthorizeOwnerRead(ctx, uid, false)
	}
	policy := security.GetFieldPolicy(ctx, key, "read")
	var match squirrel.Or
	if policy == nil || policy.IsFieldAllowed("code") {
		match = append(match, squirrel.Expr("lower(code) = lower(?)", text))
	}
	if policy == nil || policy.IsFieldAllowed("name") {
		match = append(match, squirrel.Expr("lower(name) = lower(?)", text))
	}
	if len(match) == 0 {
		return id.Nil(), domain.InvalidCatalogOwner()
	}

	const batchSize = 128
	def := g.catalogs[key]
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	base := squirrel.StatementBuilder.PlaceholderFormat(squirrel.Dollar).
		Select("id").From(def.Table).Where(match).OrderBy("id").Limit(batchSize)
	var after, found id.ID
	for {
		sql, args, err := base.Where(squirrel.Gt{"id": after}).ToSql()
		if err != nil {
			return id.Nil(), err
		}
		rows, err := q.Query(ctx, sql, args...)
		if err != nil {
			return id.Nil(), err
		}
		// Close rows before asking the service to load each candidate on the
		// same transaction. Marked rows also participate in the lookup.
		candidates, err := pgx.CollectRows(rows, pgx.RowTo[id.ID])
		if err != nil {
			return id.Nil(), err
		}
		for _, candidate := range candidates {
			err := g.handlers[key].AuthorizeOwnerRead(ctx, candidate, false)
			if appErr, ok := apperror.AsAppError(err); ok && appErr.Code == "INVALID_OWNER" {
				continue
			}
			if err != nil {
				return id.Nil(), err
			}
			if !id.IsNil(found) {
				return id.Nil(), apperror.NewValidation("Найдено несколько: укажите ID").WithDetail("field", "ownerId")
			}
			found = candidate
		}
		if len(candidates) < batchSize {
			break
		}
		after = candidates[len(candidates)-1]
	}
	if id.IsNil(found) {
		return found, domain.InvalidCatalogOwner()
	}
	cache[cacheKey] = found
	return found, nil
}
