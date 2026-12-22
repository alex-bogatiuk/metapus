package readaccess

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"fmt"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/core/tenant"
	"github.com/alex-bogatiuk/metapus/internal/domain"
	"github.com/alex-bogatiuk/metapus/internal/domain/cursor"
	"github.com/alex-bogatiuk/metapus/internal/domain/options"
)

type Purpose uint8

const (
	Suggestions Purpose = iota + 1
	LookupLimit         = 50
	lookupPages         = 8
)

// Response, presentation and internal dependencies have distinct lifetimes.
// Suggestions need no reference presentations. CEL fields are resolved by
// the typed service against its model before reading candidates.
type ReadPlan struct {
	Purpose       Purpose
	Response      domain.LookupFields
	Presentations []string
	Candidates    domain.ListFilter
}

func (s *Service) PlanLookup(ctx context.Context, key string, filter domain.ListFilter) (ReadPlan, error) {
	d, err := s.requireRows(ctx, key)
	if err != nil {
		return ReadPlan{}, err
	}
	if d.Schema == nil || !d.Schema.Listable() {
		return ReadPlan{}, apperror.NewForbidden("list unavailable")
	}
	canRead := func(name string) bool {
		field, ok := d.Schema.Field(name)
		return ok && field.Stored && field.Extension == nil && !field.WriteOnly && !options.Hidden(ctx, d.Key, "", name) && FieldAllowed(ctx, d, Field{Name: name, Column: field.PolicyKey})
	}
	if !canRead("id") {
		return ReadPlan{}, apperror.NewForbidden("identity unavailable")
	}
	filter.SkipCount, filter.CountOnly = true, false
	filter.Limit = min(max(1, filter.Limit), LookupLimit)
	plan := ReadPlan{Purpose: Suggestions, Candidates: filter}
	if d.Schema.Document() {
		plan.Response.Number = canRead("number")
	} else {
		plan.Response = domain.LookupFields{Name: canRead("name"), Code: canRead("code"), IsFolder: canRead("isFolder"), ParentID: canRead("parentId")}
	}
	return plan, nil
}

// A keyset boundary can contain a forbidden sort value or an invisible ID.
// Authenticated encryption keeps it opaque even on fully denied pages.
func newCursorCipher() cipher.AEAD {
	var key [32]byte
	rand.Read(key[:])
	block, err := aes.NewCipher(key[:])
	if err != nil {
		panic(err)
	}
	codec, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		panic(err)
	}
	return codec
}

func (s *Service) Lookup(ctx context.Context, key string, filter domain.ListFilter, source domain.LookupService) (domain.LookupPage, error) {
	var empty domain.LookupPage
	plan, err := s.PlanLookup(ctx, key, filter)
	if err != nil {
		return empty, err
	}
	user := appctx.GetUser(ctx)
	filter = plan.Candidates
	// A continuation is valid only for this session and the same selection.
	// The client may change the page size between requests.
	scope, err := json.Marshal(struct {
		Tenant, UserTenant, Principal, Session, Entity string
		Purpose                                        Purpose
		Selection                                      domain.ListFilter
	}{tenant.GetTenantID(ctx), user.TenantID, user.UserID, user.SessionID, key, plan.Purpose, domain.ListFilter{
		OrderBy: filter.OrderBy, Search: filter.Search, IDs: filter.IDs, ParentID: filter.ParentID, IsFolder: filter.IsFolder, AdvancedFilters: filter.AdvancedFilters,
	}})
	if err != nil {
		return empty, apperror.NewValidation("invalid lookup filter")
	}
	if filter.CursorReq != nil {
		token := filter.CursorReq.Token
		invalid := apperror.NewValidation("invalid lookup cursor")
		if filter.CursorReq.Direction != cursor.DirAfter || len(token) > 32768 {
			return empty, invalid
		}
		data, err := base64.RawURLEncoding.DecodeString(token)
		if err != nil {
			return empty, invalid
		}
		decoded, err := s.cursors.Open(nil, nil, data, scope)
		if err != nil {
			return empty, invalid
		}
		filter.CursorReq = &cursor.Request{Direction: cursor.DirAfter, Token: string(decoded)}
	}
	limit := filter.Limit
	result := domain.LookupPage{Items: make([]*domain.LookupRow, 0, limit)}
	seen := map[string]bool{}
	if filter.CursorReq != nil {
		seen[filter.CursorReq.Token] = true
	}
	for range lookupPages {
		if err := ctx.Err(); err != nil {
			return empty, err
		}
		filter.Limit = limit - len(result.Items)
		page, err := source.Lookup(ctx, filter, plan.Response)
		if err != nil {
			return empty, err
		}
		if len(page.Items) > filter.Limit {
			return empty, fmt.Errorf("lookup page exceeds limit")
		}
		result.Items = append(result.Items, page.Items...)
		if !page.HasMore {
			return result, nil
		}
		if page.NextCursor == "" || seen[page.NextCursor] {
			return empty, fmt.Errorf("lookup cursor did not advance")
		}
		seen[page.NextCursor] = true
		filter.CursorReq = &cursor.Request{Direction: cursor.DirAfter, Token: page.NextCursor}
		if len(result.Items) == limit {
			break
		}
	}
	result.HasMore = true
	result.NextCursor = base64.RawURLEncoding.EncodeToString(s.cursors.Seal(nil, nil, []byte(filter.CursorReq.Token), scope))
	return result, nil
}
