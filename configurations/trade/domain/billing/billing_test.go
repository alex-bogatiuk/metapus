package billing

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

func TestPaymentLink(t *testing.T) {
	const link = "https://qr.nspk.ru/AS1TESTSESSION?type=02&bank=100000000004&sum=1200&cur=RUB&crc=ABCD"
	now := time.Now()
	r := Request{State: Pending, Amount: 1200, Payload: link, Expires: now.Add(time.Minute)}
	require.Equal(t, link, r.Link(now))
	require.Empty(t, r.Link(r.Expires))
	tests := []struct{ give, want string }{
		{"https", "http"}, {"qr.nspk.ru", "qr.nspk.ru.evil.test"}, {"qr.nspk.ru", "abc@qr.nspk.ru"}, {"type=02", "type=01"}, {"1200", "1201"}, {"RUB", "EUR"}, {"ABCD", "ABCD&sum=1200"}, {"ABCD", "ABCD&token=secret"}, {"100000000004", "bank"}, {"ABCD", "ABCD#anchor"},
	}
	for _, tt := range tests {
		require.False(t, ValidLink(strings.Replace(link, tt.give, tt.want, 1), 1200), tt.want)
	}
}

func TestStatementIdentity(t *testing.T) {
	now := time.Now()
	r := Request{ID: id.New(), Payment: "42", Amount: 1200, State: Confirmed, ConfirmedAt: &now}
	s := Snapshot{Request: &r, Matches: []Match{{Receipt: id.New(), Request: &r.ID, Amount: 1200}}}
	line := Line{Account: "a", RecipientINN: "o", PayerINN: "p", Amount: 1200, Key: "k", Digest: "d", Payment: r.Payment}
	resolve := func(l Line, manual bool) (*Match, error) { return s.Resolve(&l, manual, "i", "a", "o", "p") }
	m, err := resolve(line, false)
	require.NoError(t, err)
	require.Equal(t, s.Matches[0].Receipt, m.Receipt)
	for _, change := range []func(*Line){
		func(l *Line) { l.Payment = "43" }, func(l *Line) { l.PayerINN = "q" }, func(l *Line) { l.RecipientINN = "q" }, func(l *Line) { l.Account = "b" }, func(l *Line) { l.Amount++ }, func(l *Line) { l.Invoice = "other" }, func(l *Line) { l.Payment = "" },
	} {
		bad := line
		change(&bad)
		_, err = resolve(bad, true)
		require.Error(t, err)
	}
	line.Payment = ""
	line.Invoice = "i"
	_, err = resolve(line, false)
	require.Error(t, err)
	_, err = resolve(line, true)
	require.NoError(t, err)
}
