package edo

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/closing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/integrations"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/catalog_repo"
)

const (
	// KindEDO is the integration catalog category for EDO operators.
	KindEDO integrations.Kind = "edo"
	// ProviderDiadocStaging connects exclusively to Kontur.Diadoc's isolated
	// staging sandbox (https://diadoc-api-staging.kontur.ru). Production
	// endpoints are intentionally refused until formal production approval.
	ProviderDiadocStaging integrations.Provider = "diadoc_staging"
	// ProviderEmulator is a deterministic local EDO test adapter (never claims
	// to be a production EDO operator or valid qualified electronic signature).
	ProviderEmulator integrations.Provider = "edo_emulator"
)

const _diadocStagingBaseURL = "https://diadoc-api-staging.kontur.ru"

// Providers returns the EDO integration definitions added to trade's catalog.
func Providers() []integrations.ProviderDefinition {
	return []integrations.ProviderDefinition{
		{
			ID:                  ProviderDiadocStaging,
			Label:               "Контур.Диадок (Тестовый контур)",
			Kinds:               []integrations.Kind{KindEDO},
			CanCreate:           true,
			QuotaPolicy:         integrations.QuotaPackage,
			PoolSelectionDenied: "Укажите аккаунт ЭДО в карточке организации",
			Credentials: integrations.CredentialProfile{
				KeyOnly:       true,
				RequireFields: true,
				Fields: []integrations.CredentialField{
					{Name: "api_key", Label: "Ключ разработчика (ddauth_api_client_id)"},
					{Name: "login", Label: "Логин тестового ящика"},
					{Name: "secret", Label: "Пароль тестового ящика"},
					{Name: "box_id", Label: "Идентификатор ящика (BoxId)"},
				},
			},
		},
		{
			ID:                  ProviderEmulator,
			Label:               "Эмулятор ЭДО (локальный тест)",
			Kinds:               []integrations.Kind{KindEDO},
			CanCreate:           true,
			QuotaPolicy:         integrations.QuotaPackage,
			PoolSelectionDenied: "Укажите аккаунт ЭДО в карточке организации",
			Credentials: integrations.CredentialProfile{
				KeyOnly:       true,
				RequireFields: true,
				Fields: []integrations.CredentialField{
					{Name: "login", Label: "Идентификатор стенда эмулятора"},
					{Name: "secret", Label: "Ключ стенда эмулятора"},
				},
			},
		},
	}
}

// ValidateAccount checks that accountID is an active usable EDO integration account.
func ValidateAccount(ctx context.Context, accountID id.ID, lock bool) (integrations.Provider, error) {
	provider, err := catalog_repo.AccountProvider(ctx, accountID)
	if err != nil {
		return "", apperror.NewValidation("Выберите действующий аккаунт ЭДО")
	}
	if provider != ProviderDiadocStaging && provider != ProviderEmulator {
		return "", apperror.NewValidation("Выбранный аккаунт интеграции не относится к операторам ЭДО")
	}
	check := catalog_repo.RequireUsableAccount
	if lock {
		check = catalog_repo.LockUsableAccount
	}
	if err := check(ctx, accountID, provider); err != nil {
		return "", apperror.NewValidation("Аккаунт ЭДО отключён или недоступен")
	}
	return provider, nil
}

// Connect resolves an EDO operator adapter from an integration account.
func Connect(ctx context.Context, accountID id.ID, lock bool) (closing.Operator, error) {
	provider, err := ValidateAccount(ctx, accountID, lock)
	if err != nil {
		return nil, err
	}
	creds, err := catalog_repo.AccountCredentials(ctx, accountID)
	if err != nil {
		return nil, apperror.NewValidation("Не удалось прочитать учётные данные аккаунта ЭДО")
	}
	switch provider {
	case ProviderEmulator:
		login, _ := creds.Key("login")
		if strings.TrimSpace(login) == "" {
			return nil, apperror.NewValidation("Укажите идентификатор стенда эмулятора ЭДО")
		}
		return DefaultEmulator(login), nil
	case ProviderDiadocStaging:
		apiKey, _ := creds.Key("api_key")
		login, _ := creds.Key("login")
		secret, _ := creds.Key("secret")
		boxID, _ := creds.Key("box_id")
		if apiKey == "" || login == "" || secret == "" || boxID == "" {
			return nil, apperror.NewValidation("Заполните api_key, login, secret и box_id тестового контура Контур.Диадок")
		}
		return NewDiadocStaging(apiKey, login, secret, boxID), nil
	default:
		return nil, apperror.NewValidation("Неподдерживаемый оператор ЭДО")
	}
}

// ── Test hook for overriding HTTP transport in integration tests ──────────

var (
	_transportMu       sync.RWMutex
	_overrideTransport http.RoundTripper
)

// SetTestTransport overrides the HTTP RoundTripper for Diadoc staging tests.
// Passing nil restores the standard safe HTTP transport.
func SetTestTransport(rt http.RoundTripper) {
	_transportMu.Lock()
	_overrideTransport = rt
	_transportMu.Unlock()
}

func httpClient() *http.Client {
	_transportMu.RLock()
	rt := _overrideTransport
	_transportMu.RUnlock()
	return &http.Client{
		Timeout:   15 * time.Second,
		Transport: rt,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// ── Kontur.Diadoc Staging Adapter (https://diadoc-api-staging.kontur.ru) ──

type diadocStaging struct {
	http   *http.Client
	base   string
	apiKey string
	login  string
	secret string
	boxID  string
}

// NewDiadocStaging constructs a Kontur.Diadoc staging-only operator client.
func NewDiadocStaging(apiKey, login, secret, boxID string) closing.Operator {
	return &diadocStaging{
		http:   httpClient(),
		base:   _diadocStagingBaseURL,
		apiKey: apiKey,
		login:  login,
		secret: secret,
		boxID:  boxID,
	}
}

func (d *diadocStaging) ProviderName() string { return string(ProviderDiadocStaging) }
func (d *diadocStaging) IsEmulator() bool     { return false }

func (d *diadocStaging) authenticate(ctx context.Context) (string, error) {
	payload, err := json.Marshal(struct {
		Login    string `json:"Login"`
		Password string `json:"Password"`
	}{Login: d.login, Password: d.secret})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.base+"/V3/Authenticate?type=password", bytes.NewReader(payload))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "DiadocAuth ddauth_api_client_id="+d.apiKey)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Accept", "application/json")

	resp, err := d.http.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("diadoc auth status %d", resp.StatusCode)
	}
	token := strings.Trim(strings.TrimSpace(string(data)), `"`)
	if token == "" {
		return "", fmt.Errorf("diadoc auth returned empty token")
	}
	return token, nil
}

func (d *diadocStaging) authHeader(token string) string {
	return fmt.Sprintf("DiadocAuth ddauth_api_client_id=%s, ddauth_token=%s", d.apiKey, token)
}

func diadocDocumentType(kind closing.DocKind, revNo int) string {
	switch kind {
	case closing.KindTaxCorrection:
		if revNo > 0 {
			return "UniversalCorrectionDocumentRevision"
		}
		return "UniversalCorrectionDocument"
	default:
		if revNo > 0 {
			return "UniversalTransferDocumentRevision"
		}
		return "UniversalTransferDocument"
	}
}

func (d *diadocStaging) Send(ctx context.Context, in closing.SendRequest) (closing.SendResult, error) {
	token, err := d.authenticate(ctx)
	if err != nil {
		return closing.SendResult{
			State:   closing.EDOError,
			Message: "Ошибка аутентификации в тестовом контуре Контур.Диадок: " + err.Error(),
		}, nil
	}
	docAttachment := map[string]any{
		"TypeNamedId":      diadocDocumentType(in.DocKind, in.RevisionNo),
		"Function":         in.DocFunction.XMLFunction(),
		"Version":          formatOfKind(in.DocKind),
		"CustomDocumentId": in.ClientMessageID.String(),
		"SignedContent": map[string]any{
			"Content":               base64.StdEncoding.EncodeToString(in.XMLBytes),
			"SignWithTestSignature": in.SigningMode == closing.SignStagingTestSign,
		},
	}
	if in.SigningMode == closing.SignExternalDetached && len(in.SignatureBytes) > 0 {
		sc := docAttachment["SignedContent"].(map[string]any)
		sc["Signature"] = base64.StdEncoding.EncodeToString(in.SignatureBytes)
		sc["SignWithTestSignature"] = false
	}
	body, err := json.Marshal(map[string]any{
		"FromBoxId":           d.boxID,
		"ToBoxId":             in.RecipientEDOID,
		"OperationId":         in.ClientMessageID.String(),
		"DocumentAttachments": []any{docAttachment},
	})
	if err != nil {
		return closing.SendResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.base+"/V3/PostMessage?operationId="+url.QueryEscape(in.ClientMessageID.String()), bytes.NewReader(body))
	if err != nil {
		return closing.SendResult{}, err
	}
	req.Header.Set("Authorization", d.authHeader(token))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Accept", "application/json")

	resp, err := d.http.Do(req)
	if err != nil {
		// Network timeout / dropped response: mark as UNKNOWN so caller reconciles
		// via CustomDocumentId rather than blindly sending a duplicate!
		return closing.SendResult{
			State:   closing.EDOUnknown,
			Message: "Потерян ответ тестового контура Контур.Диадок. Выполните сверку статуса перед повтором",
		}, nil
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return closing.SendResult{
			State:   closing.EDOUnknown,
			Message: "Обрыв чтения ответа Контур.Диадок. Требуется сверка",
		}, nil
	}
	if resp.StatusCode >= 500 {
		return closing.SendResult{
			State:   closing.EDOUnknown,
			Message: fmt.Sprintf("Временная ошибка Контур.Диадок (%d). Выполните сверку статуса", resp.StatusCode),
		}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return closing.SendResult{
			State:   closing.EDOError,
			Message: fmt.Sprintf("Оператор Контур.Диадок отклонил запрос (%d)", resp.StatusCode),
		}, nil
	}
	var parsed struct {
		MessageId string `json:"MessageId"`
		Entities  []struct {
			EntityId string `json:"EntityId"`
		} `json:"Entities"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil || parsed.MessageId == "" {
		return closing.SendResult{
			State:   closing.EDOUnknown,
			Message: "Нераспознанный ответ Контур.Диадок. Выполните сверку",
		}, nil
	}
	entityID := ""
	if len(parsed.Entities) > 0 {
		entityID = parsed.Entities[0].EntityId
	}
	return closing.SendResult{
		State:             closing.EDOSent,
		OperatorMessageID: parsed.MessageId,
		OperatorEntityID:  entityID,
		ExternalEventID:   "sent:" + parsed.MessageId,
		Message:           "Документ принят тестовым контуром Контур.Диадок",
	}, nil
}

func (d *diadocStaging) CheckStatus(ctx context.Context, in closing.StatusRequest) (closing.StatusResult, error) {
	if in.OperatorMessageID == "" {
		return d.Reconcile(ctx, in)
	}
	token, err := d.authenticate(ctx)
	if err != nil {
		return closing.StatusResult{}, fmt.Errorf("diadoc auth: %w", err)
	}
	u := fmt.Sprintf("%s/V6/GetMessage?boxId=%s&messageId=%s", d.base, url.QueryEscape(d.boxID), url.QueryEscape(in.OperatorMessageID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return closing.StatusResult{}, err
	}
	req.Header.Set("Authorization", d.authHeader(token))
	req.Header.Set("Accept", "application/json")

	resp, err := d.http.Do(req)
	if err != nil {
		return closing.StatusResult{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return closing.StatusResult{}, err
	}
	if resp.StatusCode == http.StatusNotFound {
		return closing.StatusResult{Found: false, State: closing.EDOError, Message: "Сообщение не найдено в Контур.Диадок"}, nil
	}
	if resp.StatusCode != http.StatusOK {
		return closing.StatusResult{}, fmt.Errorf("diadoc GetMessage status %d", resp.StatusCode)
	}
	return parseDiadocMessage(data, in.OperatorMessageID, in.OperatorEntityID)
}

func (d *diadocStaging) Reconcile(ctx context.Context, in closing.StatusRequest) (closing.StatusResult, error) {
	token, err := d.authenticate(ctx)
	if err != nil {
		return closing.StatusResult{}, fmt.Errorf("diadoc auth: %w", err)
	}
	u := fmt.Sprintf("%s/V3/GetDocuments?boxId=%s&filterCategory=Any.Outbound&customDocumentId=%s",
		d.base, url.QueryEscape(d.boxID), url.QueryEscape(in.ClientMessageID.String()))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return closing.StatusResult{}, err
	}
	req.Header.Set("Authorization", d.authHeader(token))
	req.Header.Set("Accept", "application/json")

	resp, err := d.http.Do(req)
	if err != nil {
		return closing.StatusResult{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return closing.StatusResult{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return closing.StatusResult{}, fmt.Errorf("diadoc GetDocuments status %d", resp.StatusCode)
	}
	var parsed struct {
		Documents []struct {
			MessageId     string `json:"MessageId"`
			EntityId      string `json:"EntityId"`
			DocflowStatus struct {
				PrimaryStatus struct {
					StatusText string `json:"StatusText"`
					Severity   string `json:"Severity"`
				} `json:"PrimaryStatus"`
				StatusText string `json:"StatusText"`
			} `json:"DocflowStatus"`
			DeliveryStatus string `json:"DeliveryStatus"`
			Clarification  string `json:"ClarificationText"`
		} `json:"Documents"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return closing.StatusResult{}, err
	}
	if len(parsed.Documents) == 0 {
		return closing.StatusResult{
			Found:   false,
			State:   closing.EDOError,
			Message: "Сверка подтвердила: документ не зарегистрирован в тестовом контуре Контур.Диадок, повторная отправка безопасна",
		}, nil
	}
	doc := parsed.Documents[0]
	statusText := doc.DocflowStatus.PrimaryStatus.StatusText
	if statusText == "" {
		statusText = doc.DocflowStatus.StatusText
	}
	state := mapDiadocStatus(doc.DeliveryStatus, statusText)
	return closing.StatusResult{
		Found:             true,
		State:             state,
		OperatorMessageID: doc.MessageId,
		OperatorEntityID:  doc.EntityId,
		Message:           "Сверка Контур.Диадок: " + statusText,
		Clarification:     doc.Clarification,
		Events: []closing.StatusEvent{{
			ExternalEventID: "reconcile:" + doc.MessageId + ":" + string(state),
			State:           state,
			Message:         statusText,
			Clarification:   doc.Clarification,
			OccurredAt:      time.Now().UTC(),
		}},
	}, nil
}

func parseDiadocMessage(data []byte, msgID, entityID string) (closing.StatusResult, error) {
	var parsed struct {
		MessageId      string `json:"MessageId"`
		EntityId       string `json:"EntityId"`
		DeliveryStatus string `json:"DeliveryStatus"`
		StatusText     string `json:"StatusText"`
		Clarification  string `json:"ClarificationText"`
		EventId        string `json:"EventId"`
		Entities       []struct {
			EntityId     string `json:"EntityId"`
			DocumentInfo struct {
				DocflowStatus struct {
					PrimaryStatus struct {
						StatusText string `json:"StatusText"`
						Severity   string `json:"Severity"`
					} `json:"PrimaryStatus"`
				} `json:"DocflowStatus"`
				DeliveryStatus string `json:"DeliveryStatus"`
			} `json:"DocumentInfo"`
		} `json:"Entities"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return closing.StatusResult{}, err
	}
	if parsed.MessageId != "" {
		msgID = parsed.MessageId
	}
	if parsed.EntityId != "" {
		entityID = parsed.EntityId
	}
	delivery := parsed.DeliveryStatus
	statusText := parsed.StatusText
	for _, ent := range parsed.Entities {
		if entityID == "" || ent.EntityId == entityID {
			if ent.EntityId != "" {
				entityID = ent.EntityId
			}
			if ent.DocumentInfo.DocflowStatus.PrimaryStatus.StatusText != "" {
				statusText = ent.DocumentInfo.DocflowStatus.PrimaryStatus.StatusText
			}
			if ent.DocumentInfo.DeliveryStatus != "" {
				delivery = ent.DocumentInfo.DeliveryStatus
			}
			if statusText != "" || delivery != "" {
				break
			}
		}
	}
	state := mapDiadocStatus(delivery, statusText)
	extID := parsed.EventId
	if extID == "" {
		extID = "status:" + msgID + ":" + string(state)
	}
	return closing.StatusResult{
		Found:             true,
		State:             state,
		OperatorMessageID: msgID,
		OperatorEntityID:  entityID,
		Message:           statusText,
		Clarification:     parsed.Clarification,
		Events: []closing.StatusEvent{{
			ExternalEventID: extID,
			State:           state,
			Message:         statusText,
			Clarification:   parsed.Clarification,
			OccurredAt:      time.Now().UTC(),
		}},
	}, nil
}

func mapDiadocStatus(code, text string) closing.EDOState {
	switch strings.ToLower(strings.TrimSpace(code)) {
	case "accepted", "signed", "outboundfinished":
		return closing.EDOAccepted
	case "rejected", "declined", "outboundrejected":
		return closing.EDORejected
	case "clarification", "clarification_requested", "outboundwaitingforamendment":
		return closing.EDOClarificationRequested
	case "delivered", "outbounddelivered":
		return closing.EDODelivered
	case "error", "failed":
		return closing.EDOError
	default:
		lower := strings.ToLower(text)
		switch {
		case strings.Contains(lower, "подписан") || strings.Contains(lower, "принят") || strings.Contains(lower, "завершен") || strings.Contains(lower, "завершён"):
			return closing.EDOAccepted
		case strings.Contains(lower, "отказ") || strings.Contains(lower, "отклон"):
			return closing.EDORejected
		case strings.Contains(lower, "уточнен"):
			return closing.EDOClarificationRequested
		case strings.Contains(lower, "доставл"):
			return closing.EDODelivered
		default:
			return closing.EDOSent
		}
	}
}

func formatOfKind(kind closing.DocKind) string {
	if kind == closing.KindTaxCorrection {
		return closing.FormatUKD502
	}
	return closing.FormatUPD503
}
