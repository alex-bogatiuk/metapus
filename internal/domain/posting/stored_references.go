package posting

import (
	"reflect"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
)

var (
	_typedRefType = reflect.TypeFor[entity.TypedRef]()
	_idType       = reflect.TypeFor[id.ID]()
	_idPtrType    = reflect.TypeFor[*id.ID]()
)

// StoredReferences returns the recorder and confirmed references read back from
// its persisted header, lines, and add-on tables after posting. Both composite
// (entity.TypedRef) fields and regular db-stored meta:"ref:<key>" reference
// fields (resolved through refNames) are included.
func StoredReferences(stored Postable, refNames map[string]string) map[entity.TypedRef]bool {
	allowed := map[entity.TypedRef]bool{entity.NewTypedRef(stored.GetDocumentType(), stored.GetID()): true}
	collectStoredRefs(reflect.Indirect(reflect.ValueOf(stored)), allowed, refNames)

	if doc, ok := stored.(entity.Extensible); ok {
		for _, slot := range *doc.ExtensionValues() {
			v := reflect.Indirect(reflect.ValueOf(slot))
			switch v.Kind() {
			case reflect.Struct:
				collectStoredRefs(v, allowed, refNames)
			case reflect.Map:
				iter := v.MapRange()
				for iter.Next() {
					if line := reflect.Indirect(iter.Value()); line.Kind() == reflect.Struct {
						collectStoredRefs(line, allowed, refNames)
					}
				}
			case reflect.Slice:
				collectStoredRefSlice(v, allowed, refNames)
			}
		}
	}
	return allowed
}

func collectStoredRefSlice(v reflect.Value, allowed map[entity.TypedRef]bool, refNames map[string]string) {
	elemKind := v.Type().Elem().Kind()
	if elemKind != reflect.Struct && (elemKind != reflect.Pointer || v.Type().Elem().Elem().Kind() != reflect.Struct) {
		return
	}
	for i := range v.Len() {
		item := v.Index(i)
		if item.Kind() == reflect.Pointer {
			if item.IsNil() {
				continue
			}
			item = item.Elem()
		}
		collectStoredRefs(item, allowed, refNames)
	}
}

func collectStoredRefs(v reflect.Value, allowed map[entity.TypedRef]bool, refNames map[string]string) {
	for f := range v.Type().Fields() {
		value := v.FieldByIndex(f.Index)
		if f.Anonymous && value.Kind() == reflect.Struct {
			collectStoredRefs(value, allowed, refNames)
			continue
		}
		if !f.IsExported() {
			continue
		}
		dbCol, _, _ := strings.Cut(f.Tag.Get("db"), ",")
		stored := dbCol != "" && dbCol != "-"
		switch {
		case stored && f.Type == _typedRefType:
			ref := value.Interface().(entity.TypedRef)
			if !ref.IsZero() {
				allowed[ref] = true
			}
		case stored && (f.Type == _idType || f.Type == _idPtrType) && len(refNames) > 0:
			entityName := refNames[metaRefKey(f.Tag.Get("meta"))]
			if entityName == "" {
				continue
			}
			var refID id.ID
			if f.Type == _idType {
				refID = value.Interface().(id.ID)
			} else if !value.IsNil() {
				refID = *value.Interface().(*id.ID)
			}
			if !id.IsNil(refID) {
				allowed[entity.NewTypedRef(entityName, refID)] = true
			}
		case value.Kind() == reflect.Slice:
			collectStoredRefSlice(value, allowed, refNames)
		}
	}
}

func metaRefKey(tag string) string {
	for part := range strings.SplitSeq(tag, ",") {
		part = strings.TrimSpace(part)
		if key, ok := strings.CutPrefix(part, "ref:"); ok {
			return strings.TrimSpace(key)
		}
	}
	return ""
}
