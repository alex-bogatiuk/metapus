package domain

import (
	"context"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/security"
)

// CountCandidateLimit bounds the number of records evaluated for an explicit
// count. A sentinel row distinguishes overflow from an exact fit.
const CountCandidateLimit = 5000

// CountColumns returns logical model columns required to evaluate read rules.
// The repository must resolve them against its own registered column set.
func CountColumns(filter ListFilter) []string { return filter.countColumns }

func readList[T any](ctx context.Context, filter ListFilter, key string, engine *security.PolicyEngine,
	list func(context.Context, ListFilter) (CursorListResult[T], error)) (CursorListResult[T], error) {
	var empty CursorListResult[T]
	rules := security.GetApplicableRules(ctx, key, "read")
	if filter.CountOnly {
		filter.CursorReq = nil
		filter.SkipCount = false
	}
	if len(rules) == 0 {
		return list(ctx, filter)
	}
	if engine == nil {
		return empty, apperror.NewForbidden("policy evaluator is unavailable")
	}
	filter.SkipCount = true
	if filter.CountOnly {
		var model T
		columns, ok := security.ReadRuleColumns(engine, rules, model)
		if !ok {
			return empty, nil
		}
		filter.countColumns = columns
	} else if filter.projection != nil {
		var model T
		columns, narrow := security.ReadRuleColumns(engine, rules, model)
		if !narrow {
			// Rules that inspect non-base inputs (such as extensions or the
			// complete model) require full model loading; the HTTP layer still
			// narrows the serialized row to the requested response fields.
			filter.projection = nil
		} else {
			proj := filter.projection.clone()
			proj.BaseColumns = append(proj.BaseColumns, columns...)
			filter.projection = proj
		}
	}
	result, err := list(ctx, filter)
	if err != nil {
		return empty, err
	}
	result.TotalCount = nil
	if filter.CountOnly {
		if result.HasMore || len(result.Items) > CountCandidateLimit {
			return empty, nil
		}
		var count int64
		for _, item := range result.Items {
			if err := ctx.Err(); err != nil {
				return empty, err
			}
			if engine.Evaluate(ctx, rules, "read", item) == nil {
				count++
			}
		}
		empty.TotalCount = &count
		return empty, nil
	}
	result.Items, _ = security.FilterByReadPolicy(ctx, engine, key, result.Items)
	return result, nil
}
