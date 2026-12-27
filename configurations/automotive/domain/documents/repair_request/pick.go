package repair_request

import (
	"context"
	"slices"
	"strconv"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/repair_reason"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/catalogs/work_package"
	m "github.com/alex-bogatiuk/metapus/configurations/automotive/domain/registers/maintenance"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/catalogs/item"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/entity"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

type Pick struct {
	RequestID  id.ID `json:"requestId" meta:"label:Заявка на ремонт,ref:repair_request" binding:"required"`
	Version    int   `json:"version" meta:"label:Версия заявки" binding:"gt=0"`
	ReasonCode int   `json:"reasonCode" meta:"label:Код причины" binding:"gt=0"`
	PackageID  id.ID `json:"packageId" meta:"label:Пакет ТО,ref:work_package"`
	ItemID     id.ID `json:"itemId" meta:"label:Работа,ref:item"`
}

type RateView struct {
	Basis  string `json:"basis"`
	Tariff string `json:"tariff"`
	Price  string `json:"price"`
}

type Suggestion struct {
	ItemID     id.ID          `json:"itemId"`
	Name       string         `json:"name"`
	Source     string         `json:"source"`
	PackageID  *id.ID         `json:"packageId,omitempty"`
	Quantity   types.Quantity `json:"quantity"`
	Unit       string         `json:"unit"`
	TimeNorm   types.Quantity `json:"timeNorm"`
	NormSource string         `json:"normSource"`
	Price      string         `json:"price"`
	Rates      []RateView     `json:"rates,omitempty"`
}

// Each item has its own applicability. A trim-specific quantity replaces
// the generic one for the same source, without losing common operations.
func (r *RepairRequest) components(ctx context.Context, rules Rules, sources []entity.TypedRef) (map[entity.TypedRef][]m.Component, error) {
	if len(sources) == 0 {
		return nil, nil
	}
	rows, err := rules.Components(ctx, sources)
	if err != nil {
		return nil, err
	}
	result := map[entity.TypedRef][]m.Component{}
	type key struct {
		source entity.TypedRef
		item   id.ID
	}
	pos := map[key]int{}
	for _, row := range rows {
		rank := r.match(row.ModelID, row.TrimID)
		if rank == 0 {
			continue
		}
		k := key{row.Source, row.ItemID}
		group := result[row.Source]
		if i, found := pos[k]; found {
			if rank > r.match(group[i].ModelID, group[i].TrimID) {
				group[i] = row
			}
		} else {
			pos[k] = len(group)
			result[row.Source] = append(group, row)
		}
	}
	return result, nil
}

func (r *RepairRequest) suggestions(ctx context.Context, s Sources, p Pick, reason Reason) ([]Suggestion, error) {
	if !id.IsNil(p.ItemID) {
		if !id.IsNil(p.PackageID) {
			return nil, apperror.NewValidation("Выберите пакет или отдельную работу")
		}
		return []Suggestion{{ItemID: p.ItemID, Quantity: _one, Source: "Ручной подбор"}}, nil
	}
	var keys []id.ID
	var sources []entity.TypedRef
	labels := map[entity.TypedRef]string{}
	if !id.IsNil(p.PackageID) {
		keys = []id.ID{p.PackageID}
	} else if reason.ReasonID != nil {
		ref := entity.NewTypedRef(repair_reason.Definition.Name, *reason.ReasonID)
		values, err := s.Rules.Names(ctx, "repair_reason", []id.ID{ref.ID})
		if err != nil {
			return nil, err
		}
		if values[ref.ID] == "" {
			return nil, apperror.NewValidation("Проверьте доступность причины обращения")
		}
		labels[ref] = "Причина · " + values[ref.ID]
		sources = append(sources, ref)
		keys, err = s.Rules.Packages(ctx, ref.ID)
		if err != nil {
			return nil, err
		}
	}
	packages, err := s.Rules.Names(ctx, "work_package", keys)
	if err != nil {
		return nil, err
	}
	for _, key := range keys {
		if packages[key] == "" {
			continue
		}
		ref := entity.NewTypedRef(work_package.Definition.Name, key)
		labels[ref] = "Пакет · " + packages[key]
		sources = append(sources, ref)
	}
	groups, err := r.components(ctx, s.Rules, sources)
	if err != nil {
		return nil, err
	}
	var result []Suggestion
	for _, ref := range sources {
		for _, row := range groups[ref] {
			line := Suggestion{ItemID: row.ItemID, Source: labels[ref], Quantity: row.Quantity}
			if ref.Type == work_package.Definition.Name {
				line.PackageID = &ref.ID
			}
			result = append(result, line)
		}
	}
	return result, nil
}

// Preview expands a single level of companions, including for works already
// entered manually. A circular rule can never expand the estimate indefinitely.
func (r *RepairRequest) Preview(ctx context.Context, s Sources, p Pick) ([]Suggestion, error) {
	if p.RequestID != r.ID || r.Version != p.Version || r.DeletionMark {
		return nil, apperror.NewConflict("Обновите заявку перед подбором")
	}
	index := slices.IndexFunc(r.Reasons, func(v Reason) bool { return v.ReasonCode == p.ReasonCode })
	if index < 0 {
		return nil, apperror.NewValidation("Выберите причину обращения из заявки")
	}
	rows, err := r.suggestions(ctx, s, p, r.Reasons[index])
	if err != nil {
		return nil, err
	}
	parents := slices.Clone(rows)
	if id.IsNil(p.ItemID) && id.IsNil(p.PackageID) {
		for _, l := range r.Lines {
			if l.ReasonCode == p.ReasonCode && l.ItemKind == item.Work {
				parents = append(parents, Suggestion{ItemID: l.ItemID, Quantity: l.Quantity, PackageID: l.PackageID})
			}
		}
	}
	ids := make([]id.ID, len(parents))
	for i, line := range parents {
		ids[i] = line.ItemID
	}
	items, err := s.Rules.Names(ctx, "item", ids)
	if err != nil {
		return nil, err
	}
	var works []entity.TypedRef
	classes, err := item.Read(ctx, s.Items, ids)
	if err != nil {
		return nil, err
	}
	for _, key := range ids {
		if items[key] == "" {
			return nil, apperror.NewValidation("Проверьте доступность позиций подбора")
		}
		if classes[key].Kind == item.Work {
			works = append(works, entity.NewTypedRef(item.Definition.Name, key))
		}
	}
	groups, err := r.components(ctx, s.Rules, works)
	if err != nil {
		return nil, err
	}
	for _, parent := range parents {
		for _, row := range groups[entity.NewTypedRef(item.Definition.Name, parent.ItemID)] {
			qty, err := product(parent.Quantity.Int64Scaled(), row.Quantity, _one)
			if err != nil {
				return nil, err
			}
			rows = append(rows, Suggestion{ItemID: row.ItemID, Quantity: types.NewQuantityFromInt64Scaled(qty), Source: "К работе · " + items[parent.ItemID], PackageID: parent.PackageID})
		}
	}
	candidate := *r
	candidate.Reasons = slices.Clone(r.Reasons)
	candidate.Lines = make([]Line, len(rows))
	ids = make([]id.ID, len(rows))
	for i, line := range rows {
		ids[i] = line.ItemID
		candidate.Lines[i] = Line{LineID: id.New(), ReasonCode: p.ReasonCode, ItemID: line.ItemID, Quantity: line.Quantity}
	}
	items, err = s.Rules.Names(ctx, "item", ids)
	if err != nil {
		return nil, err
	}
	for _, key := range ids {
		if items[key] == "" {
			return nil, apperror.NewValidation("Проверьте доступность сопутствующих позиций")
		}
	}
	choices := map[int][]Rate{}
	if err = candidate.calculate(ctx, nil, s, choices); err != nil {
		return nil, err
	}
	for i, l := range candidate.Lines {
		v := &rows[i]
		v.Name, v.Unit, v.TimeNorm, v.NormSource, v.Price = items[l.ItemID], l.Unit, l.TimeNorm, l.NormSource, strconv.FormatInt(int64(l.Price), 10)
		if len(choices[i]) == 0 && l.Tariff > 0 {
			choices[i] = []Rate{{Basis: _catalogRate, Tariff: l.Tariff, Price: l.Price}}
		}
		for _, choice := range choices[i] {
			v.Rates = append(v.Rates, RateView{Basis: choice.Basis, Tariff: strconv.FormatInt(int64(choice.Tariff), 10), Price: strconv.FormatInt(int64(choice.Price), 10)})
		}
		if len(v.Rates) > 1 {
			v.Price = "0"
		}
	}
	return rows, nil
}
