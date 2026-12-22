package settings

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
)

type groupValues struct {
	Days     int    `json:"days" meta:"label:Дней"`
	Partner  *id.ID `json:"partner" meta:"label:Партнёр,ref:counterparty"`
	Remind   bool   `json:"remind" meta:"label:Напоминать"`
	Greeting string `json:"greeting" meta:"label:Приветствие" binding:"required"`
}

func (v *groupValues) Validate(context.Context) error {
	if v.Days < 0 {
		return apperror.NewValidation("days are negative")
	}
	return nil
}

type groupMemory map[string]Stored

func (m groupMemory) Load(_ context.Context, key string) (Stored, error) { return m[key], nil }
func (m groupMemory) Save(_ context.Context, key string, values json.RawMessage, version int) error {
	m[key] = Stored{Values: values, Version: version + 1}
	return nil
}
func (groupMemory) LockReference(context.Context, Reference, id.ID) error { return nil }

func TestGroupValuesComeOverTheDefaults(t *testing.T) {
	partner := id.New()
	group := NewGroup(GroupDefinition{Key: "sales", Label: "Продажи"}, groupValues{Days: 3, Partner: &partner, Remind: true, Greeting: "Здравствуйте"})
	_, err := group.Get(t.Context())
	require.ErrorContains(t, err, "sales is not bound to storage")

	store := groupMemory{}
	group.Bind(store)
	got, err := group.Get(t.Context())
	require.NoError(t, err)
	require.Equal(t, groupValues{Days: 3, Partner: &partner, Remind: true, Greeting: "Здравствуйте"}, got)
	*got.Partner = id.New() // the caller's copy: the defaults stay

	// A cleared reference stays cleared, a field added later has its default,
	// one the type no longer has is ignored.
	store["sales"] = Stored{Version: 1, Values: json.RawMessage(`{"partner":null,"remind":false,"gone":1}`)}
	got, err = group.Get(t.Context())
	require.NoError(t, err)
	require.Equal(t, groupValues{Days: 3, Greeting: "Здравствуйте"}, got)
	require.Equal(t, []Reference{{Field: "partner", Label: "Партнёр", Type: "counterparty", Default: partner}}, group.References())
}

func TestGroupChecksSentValues(t *testing.T) {
	group := NewGroup(GroupDefinition{Key: "sales", Label: "Продажи"}, groupValues{})
	checked := group.Checked(func(_ context.Context, v groupValues) error {
		if v.Greeting == "taken" {
			return apperror.NewValidation("greeting is taken")
		}
		return nil
	})
	for name, tt := range map[string]struct{ sent, want string }{
		"unknown field": {`{"greeting":"a","other":1}`, "other"},
		"wrong type":    {`{"greeting":"a","days":"x"}`, "Проверьте поле «Дней»"},
		"required":      {`{"days":1}`, "Заполните поле «Приветствие»"},
		"own rule":      {`{"greeting":"a","days":-1}`, "days are negative"},
		"checked":       {`{"greeting":"taken"}`, "greeting is taken"},
		"not an object": {`[]`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := checked.accept(t.Context(), json.RawMessage(tt.sent))
			require.ErrorContains(t, err, tt.want)
			require.Less(t, apperror.GetHTTPStatus(err), 500)
		})
	}
	target := id.New()
	values, targets, err := checked.accept(t.Context(), json.RawMessage(`{"greeting":"a","partner":"`+target.String()+`"}`))
	require.NoError(t, err)
	require.JSONEq(t, `{"days":0,"greeting":"a","partner":"`+target.String()+`","remind":false}`, string(values))
	require.Equal(t, map[string]id.ID{"partner": target}, targets)
}

func TestGroupDeclarationRejectsMisuse(t *testing.T) {
	def := GroupDefinition{Key: "sales", Label: "Продажи"}
	for name, declare := range map[string]func(){
		"key":     func() { NewGroup(GroupDefinition{Key: "Sales", Label: "Продажи"}, groupValues{}) },
		"label":   func() { NewGroup(GroupDefinition{Key: "sales"}, groupValues{}) },
		"empty":   func() { NewGroup(def, struct{}{}) },
		"no json": func() { NewGroup(def, struct{ A string }{}) },
		"omitempty": func() {
			NewGroup(def, struct {
				A string `json:"a,omitempty"`
			}{})
		},
		"binding": func() {
			NewGroup(def, struct {
				A int `json:"a" binding:"min=1"`
			}{})
		},
		"secret": func() {
			NewGroup(def, struct {
				A string `json:"a" meta:"writeOnly:true"`
			}{})
		},
		"rows": func() {
			NewGroup(def, struct {
				A []groupValues `json:"a"`
			}{})
		},
	} {
		t.Run(name, func(t *testing.T) { require.Panics(t, declare) })
	}
}
