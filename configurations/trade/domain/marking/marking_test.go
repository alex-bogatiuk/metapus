package marking_test

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	m "github.com/alex-bogatiuk/metapus/configurations/trade/domain/marking"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
)

func TestD01Identity(t *testing.T) {
	const code = "0104601234567893215AbC123456789\x1d93abcd"
	const gtin = "04601234567893"
	ident, err := m.Parse(code, m.Oil, gtin)
	require.NoError(t, err)
	require.Equal(t, code[:31], ident.CIS)
	for _, bad := range []string{"", code[:31], strings.Replace(code, "\x1d", "", 1), strings.Replace(code, "abc", "абв", 1), code + " ", strings.Replace(code, "93", "00", 1)} {
		_, err = m.Parse(bad, m.Oil, gtin)
		require.Error(t, err)
	}
	_, err = m.Parse(code, m.Tire, gtin)
	require.Error(t, err)
	_, err = m.Parse(code, m.Oil, "04601234567894")
	require.Error(t, err)
}
func TestD01Transitions(t *testing.T) {
	t0 := time.Now()
	p := m.Package{Group: m.Oil, Capacity: 200000}
	r := m.Record{Product: m.Product{Item: id.New(), Organization: id.New(), Series: id.New()}, From: m.Location{Warehouse: id.New(), Bin: id.New()}, Quantity: p.Capacity, Action: m.Receive}
	full, err := m.Apply(m.State{}, r, p, id.New(), t0)
	require.NoError(t, err)
	r.Action = m.Open
	open, err := m.Apply(full, r, p, id.New(), t0)
	require.NoError(t, err)
	_, err = m.Apply(open, r, p, id.New(), t0)
	require.Error(t, err)
	r.Action = m.Consume
	r.Material = true
	r.Quantity = 45000
	_, err = m.Apply(full, r, p, id.New(), t0)
	require.Error(t, err)
	_, err = m.Apply(open, r, p, id.New(), t0.Add(-time.Hour))
	require.Error(t, err)
	s, err := m.Apply(open, r, p, id.New(), t0)
	require.NoError(t, err)
	r.Quantity = 32500
	r.Material = false
	s, err = m.Apply(s, r, p, id.New(), t0)
	require.NoError(t, err)
	require.EqualValues(t, 122500, s.Available)
	r.Quantity = 122501
	_, err = m.Apply(s, r, p, id.New(), t0)
	require.Error(t, err)
	r.Quantity = 122500
	r.From.Bin = id.New()
	_, err = m.Apply(s, r, p, id.New(), t0)
	require.Error(t, err)
}
