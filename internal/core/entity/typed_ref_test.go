package entity_test

import (
	"testing"

	"github.com/alex-bogatiuk/metapus/internal/core/entity"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
)

func TestTypedRefJSON(t *testing.T) {
	ref := entity.NewTypedRef("Doc", id.New())
	for _, tt := range []struct {
		give entity.TypedRef
		want string
	}{{ref, `{"refType":"Doc","refId":"` + ref.ID.String() + `"}`}, {entity.TypedRef{}, "null"}} {
		data, err := json.Marshal(tt.give)
		if err != nil || string(data) != tt.want {
			t.Fatal(string(data), err)
		}
		got := ref
		if err := json.Unmarshal(data, &got); err != nil || got != tt.give {
			t.Fatal(got, err)
		}
	}
	for _, give := range []string{`{"refType":"Doc"}`, `{"refId":"` + ref.ID.String() + `"}`, `{}`} {
		var got entity.TypedRef
		if json.Unmarshal([]byte(give), &got) == nil {
			t.Fatal(give)
		}
	}
}
