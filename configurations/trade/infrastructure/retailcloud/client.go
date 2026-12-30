// Package retailcloud connects the test merchant accounts selected on the POS.
// Only typed provider responses leave this package.
package retailcloud

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/application/checkout"
	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/retail/fiscal"
	"github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/edo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/integrations"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/catalog_repo"
)

const (
	_cash integrations.Provider = "cloudkassir"
	_bank integrations.Provider = "yookassa"
)

func Catalog() *integrations.Catalog {
	provider := func(p integrations.Provider, name, login string) integrations.ProviderDefinition {
		return integrations.ProviderDefinition{ID: p, Label: name, Kinds: []integrations.Kind{"retail_checkout"}, CanCreate: true, QuotaPolicy: integrations.QuotaPackage, PoolSelectionDenied: "Укажите аккаунт в кассе ККМ или банковском счёте",
			Credentials: integrations.CredentialProfile{KeyOnly: true, RequireFields: true, Fields: []integrations.CredentialField{{Name: "login", Label: login}, {Name: "secret", Label: "Секретный ключ"}}}}
	}
	kinds := append(integrations.PlatformKinds(),
		integrations.KindDefinition{ID: "retail_checkout", Label: "Кассы и эквайринг"},
		integrations.KindDefinition{ID: edo.KindEDO, Label: "Электронный документооборот (ЭДО)"},
	)
	providers := append(integrations.PlatformProviders(),
		provider(_cash, "CloudKassir", "Public ID"),
		provider(_bank, "ЮKassa", "shopId"),
		provider(SBPProvider, "Т-Банк СБП (DEMO)", "TerminalKey"),
	)
	providers = append(providers, edo.Providers()...)
	return integrations.MustCatalog(kinds, providers)
}

type client struct {
	http                     *http.Client
	login, secret, returnURL string
}

func Connect(ctx context.Context, i fiscal.Intent, s fiscal.Step) (checkout.Gateway, error) {
	account, provider := i.Account, _cash
	if s != fiscal.Register && s != fiscal.CheckReceipt {
		account, provider = i.Bank, _bank
	}
	fail := apperror.NewValidation("Проверьте тестовое подключение кассы или эквайринга")
	if account == nil || catalog_repo.LockUsableAccount(ctx, *account, provider) != nil {
		return nil, fail
	}
	creds, err := catalog_repo.AccountCredentials(ctx, *account)
	if err != nil {
		return nil, fail
	}
	login, _ := creds.Key("login")
	secret, _ := creds.Key("secret")
	if login == "" || secret == "" || strings.ContainsAny(login, ":\r\n") {
		return nil, fail
	}
	returnURL := os.Getenv("TRADE_YOOKASSA_RETURN_URL")
	if provider == _bank {
		u, err := url.Parse(returnURL)
		if !strings.HasPrefix(secret, "test_") || err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			return nil, fail
		}
	} else if login != os.Getenv("TRADE_CLOUDKASSIR_TEST_ID") {
		return nil, fail
	}
	return &client{http: transport(), login: login, secret: secret, returnURL: returnURL}, nil
}

func (c *client) Invoke(ctx context.Context, i fiscal.Intent, s fiscal.Step, ref string) fiscal.Evidence {
	if s == fiscal.Register || s == fiscal.CheckReceipt {
		return c.receipt(ctx, i, s, ref)
	}
	return c.payment(ctx, i, s, ref)
}
func call[T, R any](ctx context.Context, c *client, method, endpoint, key string, in T, out *R) bool {
	var body io.Reader
	if method == http.MethodPost {
		raw, err := json.Marshal(in)
		if err != nil {
			return false
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return false
	}
	if c.login != "" {
		req.SetBasicAuth(c.login, c.secret)
	}
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		header := "Idempotence-Key"
		if strings.HasPrefix(endpoint, "https://api.cloudpayments.ru/") {
			header = "X-Request-ID"
		}
		req.Header.Set(header, key)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return err == nil && len(data) < 1<<20 && resp.StatusCode == http.StatusOK && json.Unmarshal(data, out) == nil
}
func uncertain(reason string) fiscal.Evidence {
	return fiscal.Evidence{State: fiscal.Unknown, Reason: reason}
}

func transport() *http.Client {
	return &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
