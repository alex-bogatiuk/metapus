package delivery

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/smtp"
	"net/textproto"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/application/automation"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
)

// WebhookAdapter sends an HTTP POST request with the rendered text.
type WebhookAdapter struct {
	resolveURL    urlResolver
	clientFactory pinnedClientFactory
	newBudget     func() *retryBudget
}

func NewWebhookAdapter(internalHosts map[string]struct{}) *WebhookAdapter {
	return &WebhookAdapter{
		resolveURL:    automationResolver(internalHosts),
		clientFactory: newPinnedAutomationWebhookClient,
		newBudget:     newRetryBudget,
	}
}

func (a *WebhookAdapter) Deliver(ctx context.Context, destination map[string]any, accountConfig map[string]any, credentials []byte, message automation.Message, _ []automation.Attachment) error {
	address, ok := destination["url"].(string)
	if !ok || address == "" {
		return fmt.Errorf("missing 'url' in channel destination")
	}
	resolved, err := a.resolveURL(ctx, address, "webhookUrl")
	if err != nil {
		return fmt.Errorf("webhook url validation: %w", err)
	}
	headers := jsonHeaders()
	headers.Set("User-Agent", "Metapus-AutomationEngine/2.0")
	if secret := string(credentials); secret != "" {
		authType, _ := accountConfig["auth_type"].(string)
		if authType == "header" {
			headerName, _ := accountConfig["header_name"].(string)
			if headerName == "" {
				headerName = "X-Webhook-Secret"
			}
			headers.Set(headerName, secret)
		} else {
			headers.Set("Authorization", "Bearer "+secret)
		}
	}
	if custom, ok := accountConfig["headers"].(map[string]any); ok {
		for k, v := range custom {
			if sv, ok := v.(string); ok {
				headers.Set(k, sv)
			}
		}
	}
	client := a.clientFactory(resolved, _messageTimeout)
	defer client.CloseIdleConnections()
	result, err := a.newBudget().post(ctx, client, "webhook", resolved.Parsed.String(), headers, []byte(message.Text))
	if err != nil {
		return err
	}
	if !successful(result.status) {
		return fmt.Errorf("unexpected status %d: %s", result.status, responseText(string(result.body), string(credentials), 1024))
	}
	return nil
}

// TelegramAdapter sends a message to a Telegram chat via Bot API.
type TelegramAdapter struct {
	baseURL    string
	client     *http.Client
	fileClient *http.Client
	newBudget  func() *retryBudget
}

func NewTelegramAdapter() *TelegramAdapter {
	return &TelegramAdapter{
		baseURL:    "https://api.telegram.org",
		client:     &http.Client{Timeout: _messageTimeout, CheckRedirect: rejectRedirect},
		fileClient: &http.Client{Timeout: _fileTimeout, CheckRedirect: rejectRedirect},
		newBudget:  newRetryBudget,
	}
}

func (a *TelegramAdapter) Deliver(ctx context.Context, destination map[string]any, accountConfig map[string]any, credentials []byte, message automation.Message, attachments []automation.Attachment) error {
	chatID := destination["chat_id"]
	if chatID == nil {
		return fmt.Errorf("missing 'chat_id' in channel destination")
	}
	botToken := string(credentials)
	if botToken == "" {
		return fmt.Errorf("missing bot token in account credentials")
	}
	budget := a.newBudget()
	if len(attachments) > 0 {
		for _, att := range attachments {
			if err := a.sendDocument(ctx, budget, chatID, botToken, att, message.Text); err != nil {
				return err
			}
		}
		return nil
	}

	bodyMap := map[string]any{"chat_id": chatID, "text": message.Text}
	if pm, ok := accountConfig["parse_mode"].(string); ok && pm != "" {
		bodyMap["parse_mode"] = pm
	}
	if disable, ok := accountConfig["disable_web_page_preview"].(bool); ok && disable {
		bodyMap["disable_web_page_preview"] = true
	}
	address := a.baseURL + "/bot" + botToken + "/sendMessage"
	result, err := postJSON(ctx, budget, a.client, "telegram", address, jsonHeaders(), bodyMap)
	if err != nil {
		return err
	}
	return telegramResult(result, botToken)
}

func telegramResult(result httpResponse, token string) error {
	if result.status != http.StatusOK {
		return fmt.Errorf("telegram API returned status %d: %s", result.status, responseText(string(result.body), token, 1024))
	}
	return nil
}

// sendDocument sends a file via Telegram Bot API's sendDocument endpoint.
func (a *TelegramAdapter) sendDocument(ctx context.Context, budget *retryBudget, chatID any, botToken string, att automation.Attachment, caption string) error {
	apiURL := a.baseURL + "/bot" + botToken + "/sendDocument"

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	// Telegram expects an integer ID or a string in this multipart field.
	var chatIDText string
	switch value := chatID.(type) {
	case string:
		chatIDText = value
	case float64:
		if math.Trunc(value) != value || math.Abs(value) > 9007199254740991 {
			return fmt.Errorf("invalid numeric chat_id")
		}
		chatIDText = strconv.FormatFloat(value, 'f', -1, 64)
	case int:
		chatIDText = strconv.Itoa(value)
	case int64:
		chatIDText = strconv.FormatInt(value, 10)
	case json.Number:
		number, err := value.Int64()
		if err != nil {
			return fmt.Errorf("invalid numeric chat_id")
		}
		chatIDText = strconv.FormatInt(number, 10)
	default:
		return fmt.Errorf("invalid chat_id type")
	}
	if err := writer.WriteField("chat_id", chatIDText); err != nil {
		return fmt.Errorf("create chat_id field: %w", err)
	}

	// caption field (truncated to 1024 chars per Telegram limit)
	if caption != "" {
		captionTrunc := caption
		if len(captionTrunc) > 1024 {
			captionTrunc = captionTrunc[:1021] + "…"
		}
		cw, _ := writer.CreateFormField("caption")
		_, _ = fmt.Fprint(cw, captionTrunc)
	}

	// document file
	fw, err := writer.CreateFormFile("document", att.FileName)
	if err != nil {
		return fmt.Errorf("create document field: %w", err)
	}
	if _, err := fw.Write(att.Data); err != nil {
		return fmt.Errorf("write document data: %w", err)
	}
	_ = writer.Close()

	headers := http.Header{"Content-Type": {writer.FormDataContentType()}}
	result, err := budget.post(ctx, a.fileClient, "telegram", apiURL, headers, body.Bytes())
	if err != nil {
		return err
	}
	return telegramResult(result, botToken)
}

// EmailAdapter sends emails via net/smtp.
type EmailAdapter struct {
	send func(context.Context, string, string, string, string, []string, string) error
}

// NewEmailAdapter creates a new Email adapter.
func NewEmailAdapter() *EmailAdapter {
	return &EmailAdapter{send: deliverSMTP}
}

// Deliver sends an email message.
// accountConfig: {"smtp_host": "...", "smtp_port": "587", "from": "noreply@example.com"}
// credentials: SMTP password
// destination: {"to": "user@example.com"} or {"to": ["a@x.com", "b@x.com"]}
// message: text or HTML with an optional explicit subject
func (a *EmailAdapter) Deliver(ctx context.Context, destination map[string]any, accountConfig map[string]any, credentials []byte, message automation.Message, attachments []automation.Attachment) error {
	smtpHost, _ := accountConfig["smtp_host"].(string)
	smtpPort := emailPort(accountConfig["smtp_port"])
	from, _ := accountConfig["from"].(string)
	from = strings.TrimSpace(from)

	if smtpHost == "" || from == "" {
		return fmt.Errorf("missing smtp_host or from in account config")
	}

	// Parse recipients
	var recipients []string
	switch to := destination["to"].(type) {
	case string:
		recipients = strings.Split(to, ",")
	case []any:
		recipients = make([]string, 0, len(to))
		for _, v := range to {
			if s, ok := v.(string); ok {
				recipients = append(recipients, s)
			}
		}
	case []string:
		recipients = to
	default:
		return fmt.Errorf("missing or invalid 'to' in channel destination")
	}

	if len(recipients) == 0 {
		return fmt.Errorf("no recipients specified")
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	if strings.ContainsAny(from, "\r\n") {
		return fmt.Errorf("invalid 'from' address in account config")
	}
	cleanRecipients := make([]string, 0, len(recipients))
	for _, rcpt := range recipients {
		rcpt = strings.TrimSpace(rcpt)
		if rcpt == "" {
			continue
		}
		if strings.ContainsAny(rcpt, "\r\n") {
			return fmt.Errorf("invalid recipient address in channel destination")
		}
		cleanRecipients = append(cleanRecipients, rcpt)
	}
	if len(cleanRecipients) == 0 {
		return fmt.Errorf("no valid recipients specified")
	}
	recipients = cleanRecipients

	// Parse subject from payload: first line = subject, rest = body
	subject, body := message.Subject, message.Text
	if subject == "" {
		subject = "Notification"
		if idx := strings.Index(body, "\n"); idx > 0 {
			subject = strings.TrimSpace(body[:idx])
			body = strings.TrimSpace(body[idx+1:])
		}
	}
	encodedSubject := mime.QEncoding.Encode("utf-8", sanitizeSMTPHeaderValue(subject))

	// Build email message
	contentType, _ := accountConfig["content_type"].(string)
	contentType = sanitizeSMTPHeaderValue(contentType)
	if contentType == "" {
		contentType = "text/plain"
	}

	if message.HTML != "" {
		contentType = "text/html"
		body = message.HTML
	}

	var msgBuf bytes.Buffer

	if len(attachments) == 0 {
		// Simple email without attachments
		fmt.Fprintf(&msgBuf, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: %s; charset=UTF-8\r\n\r\n%s",
			from,
			strings.Join(recipients, ", "),
			encodedSubject,
			contentType,
			body,
		)
	} else {
		// MIME multipart/mixed with attachments
		mpWriter := multipart.NewWriter(&msgBuf)
		boundary := mpWriter.Boundary()

		fmt.Fprintf(&msgBuf, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=%s\r\n\r\n",
			from,
			strings.Join(recipients, ", "),
			encodedSubject,
			boundary,
		)

		// Body part
		bodyHeader := make(textproto.MIMEHeader)
		bodyHeader.Set("Content-Type", contentType+"; charset=UTF-8")
		bodyPart, _ := mpWriter.CreatePart(bodyHeader)
		_, _ = fmt.Fprint(bodyPart, body)

		// Attachment parts
		for _, att := range attachments {
			attHeader := make(textproto.MIMEHeader)
			attMime := sanitizeSMTPHeaderValue(att.MimeType)
			if attMime == "" {
				attMime = "application/octet-stream"
			}
			attHeader.Set("Content-Type", attMime)
			disposition := mime.FormatMediaType("attachment", map[string]string{
				"filename": sanitizeSMTPHeaderValue(att.FileName),
			})
			if disposition == "" {
				disposition = "attachment"
			}
			attHeader.Set("Content-Disposition", disposition)
			attHeader.Set("Content-Transfer-Encoding", "base64")

			attPart, _ := mpWriter.CreatePart(attHeader)
			encoder := base64.NewEncoder(base64.StdEncoding, attPart)
			_, _ = encoder.Write(att.Data)
			_ = encoder.Close()
		}
		_ = mpWriter.Close()
	}

	return a.send(ctx, smtpHost, smtpPort, from, string(credentials), recipients, msgBuf.String())
}

func emailPort(value any) string {
	switch port := value.(type) {
	case string:
		if numeric, err := strconv.ParseInt(port, 10, 64); err == nil {
			return strconv.FormatInt(numeric, 10)
		}
		if port != "" {
			return port
		}
	case float64:
		return strconv.FormatFloat(port, 'f', -1, 64)
	case int:
		return strconv.Itoa(port)
	case int64:
		return strconv.FormatInt(port, 10)
	case json.Number:
		return string(port)
	}
	return "587"
}

// SMTPOutcome classifies the physical delivery certainty of an SMTP send.
type SMTPOutcome string

const (
	// SMTPSent means the SMTP server accepted DATA completion (250 OK).
	SMTPSent SMTPOutcome = "sent"
	// SMTPFailedBeforeSend means transmission failed before DATA acceptance
	// (dial, TLS, AUTH, MAIL, RCPT, DATA start, or explicit 4xx/5xx rejection).
	SMTPFailedBeforeSend SMTPOutcome = "failed_before_send"
	// SMTPUnknown means the connection or deadline failed while awaiting the
	// server's final response to DATA completion; automatic retry may duplicate.
	SMTPUnknown SMTPOutcome = "unknown"
)

func smtpTLSConfig(smtpHost string) (*tls.Config, error) {
	cfg := &tls.Config{ServerName: smtpHost, MinVersion: tls.VersionTLS12}
	certFile := strings.TrimSpace(os.Getenv("SSL_CERT_FILE"))
	if certFile == "" {
		return cfg, nil
	}
	pemBytes, err := os.ReadFile(certFile)
	if err != nil {
		return nil, fmt.Errorf("read SSL_CERT_FILE: %w", err)
	}
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM(pemBytes) {
		return nil, fmt.Errorf("parse SSL_CERT_FILE: no valid PEM certificates")
	}
	cfg.RootCAs = pool
	return cfg, nil
}

func deliverSMTP(ctx context.Context, smtpHost, smtpPort, from, password string, recipients []string, msg string) error {
	_, err := SendSMTPDetailed(ctx, smtpHost, smtpPort, from, password, recipients, msg)
	return err
}

// SendSMTPDetailed delivers an RFC 5322 email message over mandatory TLS/STARTTLS
// and classifies whether a failure occurred definitely before acceptance or with
// an uncertain outcome during DATA completion.
func SendSMTPDetailed(ctx context.Context, smtpHost, smtpPort, from, password string, recipients []string, msg string) (SMTPOutcome, error) {
	// Mandatory TLS for SMTP to prevent credential leakage via MITM.
	var auth smtp.Auth
	if password != "" {
		auth = smtp.PlainAuth("", from, password, smtpHost)
	}

	addr := net.JoinHostPort(smtpHost, smtpPort)
	tlsConfig, err := smtpTLSConfig(smtpHost)
	if err != nil {
		return SMTPFailedBeforeSend, fmt.Errorf("smtp tls config: %w", err)
	}

	const _smtpMaxTimeout = 30 * time.Second
	deadline := time.Now().Add(_smtpMaxTimeout)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	dialer := &net.Dialer{Timeout: 10 * time.Second, Deadline: deadline}

	var client *smtp.Client
	if smtpPort == "465" {
		conn, err := tls.DialWithDialer(dialer, "tcp", addr, tlsConfig)
		if err != nil {
			return SMTPFailedBeforeSend, fmt.Errorf("smtp tls dial: %w", err)
		}
		_ = conn.SetDeadline(deadline)
		c, err := smtp.NewClient(conn, smtpHost)
		if err != nil {
			_ = conn.Close()
			return SMTPFailedBeforeSend, fmt.Errorf("smtp new client (tls): %w", err)
		}
		client = c
	} else {
		plainConn, err := dialer.DialContext(ctx, "tcp", addr)
		if err != nil {
			return SMTPFailedBeforeSend, fmt.Errorf("smtp dial: %w", err)
		}
		_ = plainConn.SetDeadline(deadline)
		c, err := smtp.NewClient(plainConn, smtpHost)
		if err != nil {
			_ = plainConn.Close()
			return SMTPFailedBeforeSend, fmt.Errorf("smtp new client: %w", err)
		}
		if err := c.StartTLS(tlsConfig); err != nil {
			_ = c.Close()
			return SMTPFailedBeforeSend, fmt.Errorf("smtp STARTTLS required but failed: %w", err)
		}
		client = c
	}

	return sendSMTPMessageDetailed(client, auth, from, recipients, msg)
}

func sanitizeSMTPHeaderValue(v string) string {
	v = strings.ReplaceAll(v, "\r", " ")
	v = strings.ReplaceAll(v, "\n", " ")
	return strings.TrimSpace(v)
}

func sendSMTPMessageDetailed(client *smtp.Client, auth smtp.Auth, from string, recipients []string, msg string) (SMTPOutcome, error) {
	if auth != nil {
		if err := client.Auth(auth); err != nil {
			_ = client.Close()
			return SMTPFailedBeforeSend, fmt.Errorf("smtp auth: %w", err)
		}
	}
	if err := client.Mail(from); err != nil {
		_ = client.Close()
		return SMTPFailedBeforeSend, fmt.Errorf("smtp mail: %w", err)
	}
	for _, rcpt := range recipients {
		if err := client.Rcpt(rcpt); err != nil {
			_ = client.Close()
			return SMTPFailedBeforeSend, fmt.Errorf("smtp rcpt: %w", err)
		}
	}
	wc, err := client.Data()
	if err != nil {
		_ = client.Close()
		return SMTPFailedBeforeSend, fmt.Errorf("smtp data: %w", err)
	}
	if _, err := wc.Write([]byte(msg)); err != nil {
		_ = wc.Close()
		_ = client.Close()
		var protoErr *textproto.Error
		if errors.As(err, &protoErr) {
			return SMTPFailedBeforeSend, fmt.Errorf("smtp write rejected: %w", err)
		}
		return SMTPUnknown, fmt.Errorf("smtp write interrupted: %w", err)
	}
	if err := wc.Close(); err != nil {
		_ = client.Close()
		var protoErr *textproto.Error
		if errors.As(err, &protoErr) {
			return SMTPFailedBeforeSend, fmt.Errorf("smtp data rejected: %w", err)
		}
		return SMTPUnknown, fmt.Errorf("smtp data outcome unknown: %w", err)
	}
	// DATA was confirmed accepted (250 OK) by the SMTP peer; ignore QUIT error.
	_ = client.Quit()
	return SMTPSent, nil
}

// BuildPlainEmailMessage builds an RFC 5322 UTF-8 text/plain email message.
func BuildPlainEmailMessage(from string, recipients []string, subject, body string) string {
	encodedSubject := mime.QEncoding.Encode("utf-8", sanitizeSMTPHeaderValue(subject))
	var msgBuf bytes.Buffer
	fmt.Fprintf(&msgBuf, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s",
		sanitizeSMTPHeaderValue(from),
		strings.Join(recipients, ", "),
		encodedSubject,
		body,
	)
	return msgBuf.String()
}

// EmailPort extracts the SMTP port string from account config, defaulting to 587.
func EmailPort(value any) string { return emailPort(value) }
