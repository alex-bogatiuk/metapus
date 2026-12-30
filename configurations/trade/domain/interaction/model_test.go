package interaction

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

func TestEvent(t *testing.T) {
	now := time.Now()
	for _, tt := range []struct {
		give string
		want bool
	}{{"phone", true}, {"chat", true}, {"email", true}, {"meeting", true}, {"sms", true}, {"", false}, {"other", false}} {
		e := Event{OrganizationID: id.New(), Channel: tt.give, Subject: "Позвонить"}
		require.Equal(t, tt.want, e.Register(now) == nil)
	}
	e := Event{OrganizationID: id.New(), Channel: "phone", Caller: " "}
	require.Error(t, e.Register(now))
	e.Phone = "123"
	require.NoError(t, e.Register(now))
	require.Error(t, e.Apply(Change{Action: "plan", Goal: "Уточнить", DueAt: &now}, now))
	require.Error(t, e.Apply(Change{Action: "done", Result: "Да"}, now))
	require.NoError(t, e.Apply(Change{Action: "cancelled"}, now))
	require.Error(t, e.Apply(Change{Action: "assign", EmployeeID: new(id.New())}, now))
	require.NoError(t, e.Apply(Change{Action: "link", CustomerID: new(id.New())}, now))
	require.Error(t, e.Apply(Change{Action: "link", CustomerID: new(id.New())}, now))
	require.Equal(t, 3, e.Version)
}

func TestChannelConsent(t *testing.T) {
	c := Contact{}
	require.Error(t, c.Edit("", "123", ""))
	require.NoError(t, c.Edit("Иван", "123", "i@example.org"))
	require.NoError(t, c.Communication("prefer", "sms", ""))
	require.Empty(t, c.SMSConsent)
	require.Error(t, c.Communication("consent", "sms", "revoked"))
	for _, ch := range []string{"sms", "email", "phone"} {
		require.NoError(t, c.Communication("consent", ch, "granted"))
	}
	require.NoError(t, c.Edit("Иван", "456", "i@example.org"))
	require.Empty(t, c.SMSConsent)
	require.Empty(t, c.PhoneConsent)
	require.Empty(t, c.Preferred)
	require.Equal(t, "granted", c.EmailConsent)
	require.NoError(t, c.Communication("consent", "email", "revoked"))
	require.NoError(t, c.Edit("Иван", "456", ""))
	require.Empty(t, c.EmailConsent)
	require.Error(t, c.Communication("consent", "email", "granted"))
}
