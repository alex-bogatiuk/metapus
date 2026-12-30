// Package messaging exposes controlled outbound email delivery over the
// platform's automation email accounts (sys_automation_accounts) for
// configurations without revealing secrets, account tables or raw SMTP details.
package messaging

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/domain/automations"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/automation/delivery"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
)

// EmailAccount is the safe summary of a platform email sender account.
// Credentials and internal SMTP settings are never included.
type EmailAccount struct {
	ID       id.ID  `json:"id"`
	Name     string `json:"name"`
	From     string `json:"from"`
	IsActive bool   `json:"isActive"`
	Status   string `json:"status"`
}

// SendOutcome distinguishes confirmed acceptance, confirmed pre-send failure,
// unavailable account/transport and unknown delivery outcome.
type SendOutcome string

const (
	OutcomeSent               SendOutcome = "sent"
	OutcomeFailedBeforeSend   SendOutcome = "failed_before_send"
	OutcomeUnknown            SendOutcome = "unknown"
	OutcomeAccountUnavailable SendOutcome = "account_unavailable"
)

// SendResult describes the safe outcome of an email send attempt.
// SafeError never contains recipient addresses, credentials or message bodies.
type SendResult struct {
	Outcome    SendOutcome
	ReasonCode string
	SafeError  string
}

type smtpSendFunc func(ctx context.Context, smtpHost, smtpPort, from, password string, recipients []string, msg string) (delivery.SMTPOutcome, error)

// ListEmailAccounts returns all non-deleted email automation accounts of the tenant.
func ListEmailAccounts(ctx context.Context) ([]EmailAccount, error) {
	accounts, err := postgres.NewAutomationAccountRepo().List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]EmailAccount, 0, len(accounts))
	for _, a := range accounts {
		if a.AccountType != automations.AccountEmail {
			continue
		}
		from, _ := a.Config["from"].(string)
		out = append(out, EmailAccount{
			ID:       a.ID,
			Name:     a.Name,
			From:     strings.TrimSpace(from),
			IsActive: a.IsActive,
			Status:   string(a.Status),
		})
	}
	return out, nil
}

// GetEmailAccount returns one non-deleted email automation account or NotFound.
func GetEmailAccount(ctx context.Context, accountID id.ID) (*EmailAccount, error) {
	a, err := postgres.NewAutomationAccountRepo().GetByID(ctx, accountID)
	if err != nil {
		return nil, err
	}
	if a.AccountType != automations.AccountEmail {
		return nil, apperror.NewValidation("Выбранный аккаунт автоматизации не является почтовым (Email)").WithDetail("field", "emailAccountId")
	}
	from, _ := a.Config["from"].(string)
	return &EmailAccount{
		ID:       a.ID,
		Name:     a.Name,
		From:     strings.TrimSpace(from),
		IsActive: a.IsActive,
		Status:   string(a.Status),
	}, nil
}

// SendEmail sends a plain-text UTF-8 email using a platform automation email
// account. It refuses to run inside an open database transaction so external
// SMTP I/O never holds DB locks or connections.
func SendEmail(ctx context.Context, accountID id.ID, to, subject, body string) (SendResult, error) {
	return sendEmailWith(ctx, accountID, to, subject, body, delivery.SendSMTPDetailed)
}

func sendEmailWith(ctx context.Context, accountID id.ID, to, subject, body string, send smtpSendFunc) (SendResult, error) {
	if txm := postgres.MustGetTxManager(ctx); txm.GetTx(ctx) != nil {
		return SendResult{
			Outcome:    OutcomeFailedBeforeSend,
			ReasonCode: "tx_active",
			SafeError:  "Внешняя отправка email запрещена внутри транзакции базы данных",
		}, fmt.Errorf("messaging.SendEmail called inside an active database transaction")
	}

	recipient := strings.TrimSpace(to)
	addr, err := mail.ParseAddress(recipient)
	if err != nil || addr.Address != recipient || strings.ContainsAny(recipient, "\r\n") {
		return SendResult{
			Outcome:    OutcomeFailedBeforeSend,
			ReasonCode: "invalid_recipient",
			SafeError:  "Некорректный адрес получателя",
		}, nil
	}

	repo := postgres.NewAutomationAccountRepo()
	account, err := repo.GetByID(ctx, accountID)
	if err != nil {
		if apperror.IsNotFound(err) {
			return SendResult{
				Outcome:    OutcomeAccountUnavailable,
				ReasonCode: "account_not_found",
				SafeError:  "Почтовый аккаунт не найден или удалён",
			}, nil
		}
		return SendResult{}, err
	}
	if account.AccountType != automations.AccountEmail {
		return SendResult{
			Outcome:    OutcomeAccountUnavailable,
			ReasonCode: "account_wrong_type",
			SafeError:  "Выбранный аккаунт не поддерживает отправку Email",
		}, nil
	}
	if !account.IsActive {
		return SendResult{
			Outcome:    OutcomeAccountUnavailable,
			ReasonCode: "account_disabled",
			SafeError:  "Почтовый транспорт отключён",
		}, nil
	}

	smtpHost, _ := account.Config["smtp_host"].(string)
	smtpHost = strings.TrimSpace(smtpHost)
	smtpPort := delivery.EmailPort(account.Config["smtp_port"])
	from, _ := account.Config["from"].(string)
	from = strings.TrimSpace(from)
	if smtpHost == "" || from == "" {
		return SendResult{
			Outcome:    OutcomeAccountUnavailable,
			ReasonCode: "account_misconfigured",
			SafeError:  "Не заполнены параметры почтового аккаунта (smtp_host/from)",
		}, nil
	}

	creds, err := repo.ReadCredentials(ctx, accountID)
	if err != nil {
		if apperror.IsNotFound(err) {
			return SendResult{
				Outcome:    OutcomeAccountUnavailable,
				ReasonCode: "account_not_found",
				SafeError:  "Почтовый аккаунт не найден или удалён",
			}, nil
		}
		return SendResult{
			Outcome:    OutcomeFailedBeforeSend,
			ReasonCode: "credentials_unavailable",
			SafeError:  "Не удалось расшифровать учётные данные почтового аккаунта",
		}, nil
	}

	rawMsg := delivery.BuildPlainEmailMessage(from, []string{recipient}, subject, body)
	outcome, sendErr := send(ctx, smtpHost, smtpPort, from, string(creds), []string{recipient}, rawMsg)

	// Record account health without leaking recipient addresses or credentials.
	switch outcome {
	case delivery.SMTPSent:
		_ = repo.UpdateLastResult(ctx, accountID, true, nil)
		return SendResult{Outcome: OutcomeSent}, nil
	case delivery.SMTPUnknown:
		safe := safeSMTPError(sendErr, true)
		_ = repo.UpdateLastResult(ctx, accountID, false, &safe)
		return SendResult{
			Outcome:    OutcomeUnknown,
			ReasonCode: "smtp_outcome_unknown",
			SafeError:  safe,
		}, nil
	default:
		safe := safeSMTPError(sendErr, false)
		_ = repo.UpdateLastResult(ctx, accountID, false, &safe)
		return SendResult{
			Outcome:    OutcomeFailedBeforeSend,
			ReasonCode: "smtp_failed_before_send",
			SafeError:  safe,
		}, nil
	}
}

func safeSMTPError(err error, unknown bool) string {
	if err == nil {
		if unknown {
			return "Результат передачи SMTP неизвестен; требуется сверка"
		}
		return "Ошибка передачи почтового транспорта до отправки"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		if unknown {
			return "Истёк таймаут ожидания подтверждения SMTP после передачи письма"
		}
		return "Истёк таймаут подключения к почтовому серверу"
	}
	if errors.Is(err, context.Canceled) {
		if unknown {
			return "Операция прервана во время подтверждения SMTP"
		}
		return "Операция прервана до отправки письма"
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "STARTTLS"), strings.Contains(msg, "tls"):
		return "Ошибка защищённого соединения TLS/STARTTLS с почтовым сервером"
	case strings.Contains(msg, "smtp auth"):
		return "Ошибка аутентификации почтового аккаунта"
	case strings.Contains(msg, "smtp dial"):
		return "Почтовый сервер недоступен"
	case strings.Contains(msg, "smtp rcpt"):
		return "Почтовый сервер отклонил адрес получателя"
	case strings.Contains(msg, "smtp mail"):
		return "Почтовый сервер отклонил адрес отправителя"
	case strings.Contains(msg, "smtp data rejected"):
		return "Почтовый сервер отклонил сообщение"
	case unknown:
		return "Потерян ответ почтового сервера после передачи письма; требуется сверка"
	default:
		return "Сбой почтового транспорта до передачи сообщения"
	}
}
