// Package registermeta describes declarative accumulation registers for
// reads: the read registry's entry of a register, from which its report
// views, field policies and permission follow.
package registermeta

import (
	"maps"
	"slices"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/types"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers"
	"github.com/alex-bogatiuk/metapus/internal/domain/registers/accumulation"
	"github.com/alex-bogatiuk/metapus/internal/metadata"
)

// ReadPermission is the permission to read an accumulation register's rows:
// its report views and the document's movements of it.
func ReadPermission(key string) string { return "register:" + key + ":read" }

// Describe describes the register s for reads. Its fields
// use JSON names and column-based policies; recorder is one logical
// composite reference over documents.
func Describe(s *accumulation.Schema, documents []string) metadata.EntityDef {
	meta := &metadata.RegisterMeta{
		Balances:           s.Kind == accumulation.Balances,
		MovementsTable:     s.MovementsTable(),
		BalancesTable:      s.BalancesTable(),
		MonthlyTotalsTable: s.MonthlyTotalsTable(), MonthlyBoundariesTable: s.MonthlyBoundariesTable(), MonthlyDirtyTable: s.MonthlyDirtyTable(),
	}
	def := metadata.EntityDef{
		Name:           s.Key,
		Key:            s.Key,
		Type:           metadata.TypeRegister,
		Presentation:   metadata.Presentation{Singular: s.Label, Plural: s.Label},
		TableName:      s.MovementsTable(),
		ReadPermission: ReadPermission(s.Key),
		ReadModel:      s.MovementZero(),
		RLSDimensions:  maps.Clone(s.RLSDimensions),
		Register:       meta,
	}
	def.Fields = append(def.Fields,
		metadata.FieldDef{Name: "period", DBColumn: "period", Label: "Период", Type: metadata.TypeDatetime},
		metadata.FieldDef{Name: "recorder", DBColumn: "recorder", Label: "Регистратор", Type: metadata.TypeTypedRef, AllowedRefTypes: slices.Clone(documents)},
	)
	if meta.Balances {
		def.Fields = append(def.Fields, metadata.FieldDef{Name: "recordType", DBColumn: "record_type", Label: "Вид движения", Type: metadata.TypeEnum, EnumValues: RecordTypeValues()})
	}
	for i, f := range slices.Concat(s.Dimensions, s.Attributes) {
		field := metadata.RegisterField{Column: f.Column, Label: f.Label, Ref: f.Ref, Optional: f.Optional}
		fd := metadata.FieldDef{Option: f.Option, Name: f.JSON, DBColumn: f.Column, Label: f.Label}
		switch f.Type {
		case registers.FieldRef:
			field.Type = metadata.RegisterRef
			fd.Type, fd.ReferenceType = metadata.TypeReference, f.Ref
		case registers.FieldTypedRef:
			field.Type = metadata.RegisterTypedRef
			field.RefTypes = slices.Clone(f.AllowedRefTypes)
			fd.Type, fd.AllowedRefTypes = metadata.TypeTypedRef, slices.Clone(f.AllowedRefTypes)
		case registers.FieldDate:
			field.Type = metadata.RegisterDate
			fd.Type = metadata.TypeDate
		default:
			field.Type = metadata.RegisterText
			fd.Type = metadata.TypeString
			if fd.EnumValues = f.EnumValues(); len(fd.EnumValues) > 0 {
				fd.Type = metadata.TypeEnum
			}
		}
		if i < len(s.Dimensions) {
			meta.Dimensions = append(meta.Dimensions, field)
		} else {
			meta.Attributes = append(meta.Attributes, field)
		}
		def.Fields = append(def.Fields, fd)
	}
	for _, f := range s.Resources {
		field := metadata.RegisterField{Column: f.Column, Label: f.Label, Currency: f.Currency}
		fd := metadata.FieldDef{Name: f.JSON, DBColumn: f.Column, Label: f.Label}
		if f.Type == registers.FieldAmount {
			field.Type = metadata.RegisterAmount
			fd.Type = metadata.TypeMoney
		} else {
			field.Type = metadata.RegisterQuantity
			fd.Type, fd.ValueScale = metadata.TypeNumber, int(types.QuantityScale)
		}
		meta.Resources = append(meta.Resources, field)
		def.Fields = append(def.Fields, fd)
	}
	return def
}

// RecordTypeValues names the kinds of a movement of balances.
func RecordTypeValues() []metadata.EnumValue {
	return []metadata.EnumValue{
		{Value: string(entity.RecordTypeReceipt), Label: "Приход"},
		{Value: string(entity.RecordTypeExpense), Label: "Расход"},
	}
}
