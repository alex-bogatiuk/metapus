package backend

import (
	"context"
	"fmt"
	"math/big"
	"time"
	"vault-plugin-secrets-tron/internal/json"
	"vault-plugin-secrets-tron/internal/tron"

	"github.com/hashicorp/vault/sdk/logical"
)

// withdrawalWindow records what left the tenant through withdrawals and
// treasury withdrawals over the last 24 hours, in one-minute buckets: per
// token in its minor units and for the tenant in US cents.
type withdrawalWindow struct {
	Tokens map[string][]tokenBucket `json:"tokens"`
	Tenant []centsBucket            `json:"tenant"`
	Refund []centsBucket            `json:"refund,omitempty"`
}

type tokenBucket struct {
	At    int64  `json:"at"`
	Minor string `json:"minor"`
}

type centsBucket struct {
	At    int64 `json:"at"`
	Cents int64 `json:"cents"`
}

func withdrawalWindowKey(tenantID string) string {
	return tenantStorageKey(tenantID, "withdrawal-window")
}

// reserveWithdrawal checks the token and tenant windows of the active bundle
// and records the amount. It runs under signMu once per newly signed
// transaction, so an exact retry or a consumed intent is never counted twice.
func reserveWithdrawal(ctx context.Context, storage logical.Storage, tenantID string, windows tron.WithdrawalWindows, token tron.TokenWindow, amount tron.RawAmount, refund bool, now time.Time) error {
	value, err := amount.BigInt()
	if err != nil {
		return fmt.Errorf("invalid amount")
	}
	cents, err := token.USDCents(amount)
	if err != nil {
		return err
	}
	var window withdrawalWindow
	entry, err := storage.Get(ctx, withdrawalWindowKey(tenantID))
	if err != nil {
		return fmt.Errorf("read withdrawal window")
	}
	if entry != nil {
		if err := json.Unmarshal(entry.Value, &window); err != nil {
			return fmt.Errorf("withdrawal window is corrupted")
		}
	}
	if window.Tokens == nil {
		window.Tokens = map[string][]tokenBucket{}
	}
	dayStart, hourStart := now.Add(-24*time.Hour).Unix(), now.Add(-time.Hour).Unix()
	minute := now.Unix() - now.Unix()%60

	key := token.Key()
	var keptTokens []tokenBucket
	hourMinor, dayMinor := new(big.Int), new(big.Int)
	for _, bucket := range window.Tokens[key] {
		if bucket.At <= dayStart {
			continue
		}
		minor, ok := new(big.Int).SetString(bucket.Minor, 10)
		if !ok {
			return fmt.Errorf("withdrawal window is corrupted")
		}
		keptTokens = append(keptTokens, bucket)
		dayMinor.Add(dayMinor, minor)
		if bucket.At > hourStart {
			hourMinor.Add(hourMinor, minor)
		}
	}
	hourLimit, _ := token.HourMinor.BigInt()
	dayLimit, _ := token.DayMinor.BigInt()
	if new(big.Int).Add(hourMinor, value).Cmp(hourLimit) > 0 {
		return fmt.Errorf("token hourly withdrawal window exhausted")
	}
	if new(big.Int).Add(dayMinor, value).Cmp(dayLimit) > 0 {
		return fmt.Errorf("token daily withdrawal window exhausted")
	}

	var keptTenant []centsBucket
	var hourCents, dayCents int64
	for _, bucket := range window.Tenant {
		if bucket.At <= dayStart {
			continue
		}
		keptTenant = append(keptTenant, bucket)
		dayCents += bucket.Cents
		if bucket.At > hourStart {
			hourCents += bucket.Cents
		}
	}
	if hourCents+cents > windows.TenantHourUSDCents {
		return fmt.Errorf("tenant hourly withdrawal window exhausted")
	}
	if dayCents+cents > windows.TenantDayUSDCents {
		return fmt.Errorf("tenant daily withdrawal window exhausted")
	}

	if n := len(keptTokens); n > 0 && keptTokens[n-1].At == minute {
		previous, _ := new(big.Int).SetString(keptTokens[n-1].Minor, 10)
		keptTokens[n-1].Minor = previous.Add(previous, value).String()
	} else {
		keptTokens = append(keptTokens, tokenBucket{At: minute, Minor: value.String()})
	}
	if n := len(keptTenant); n > 0 && keptTenant[n-1].At == minute {
		keptTenant[n-1].Cents += cents
	} else {
		keptTenant = append(keptTenant, centsBucket{At: minute, Cents: cents})
	}
	if refund {
		var keptRefund []centsBucket
		var refundDay int64
		for _, bucket := range window.Refund {
			if bucket.At > dayStart {
				keptRefund = append(keptRefund, bucket)
				refundDay += bucket.Cents
			}
		}
		if refundDay+cents > windows.RefundDayUSDCents {
			return fmt.Errorf("tenant daily refund window exhausted")
		}
		window.Refund = append(keptRefund, centsBucket{At: minute, Cents: cents})
	}
	window.Tokens[key] = keptTokens
	window.Tenant = keptTenant
	payload, err := json.Marshal(window)
	if err != nil {
		return err
	}
	return storage.Put(ctx, &logical.StorageEntry{Key: withdrawalWindowKey(tenantID), Value: payload, SealWrap: true})
}
