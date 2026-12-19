package automations

import (
	"math"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
)

var _slackChannelID = regexp.MustCompile(`^[CGD][A-Z0-9]{2,}$`)

func invalidSetting(field string) error {
	return apperror.NewValidation("invalid or missing "+field).WithDetail("field", field)
}

func nonemptyString(value any) bool {
	s, ok := value.(string)
	return ok && strings.TrimSpace(s) != ""
}

func integerSetting(value any) (int64, bool) {
	switch n := value.(type) {
	case int:
		return int64(n), true
	case int64:
		return n, true
	case json.Number:
		i, err := n.Int64()
		return i, err == nil
	case float64:
		if math.Trunc(n) == n && math.Abs(n) <= 9007199254740991 {
			return int64(n), true
		}
	case string:
		i, err := strconv.ParseInt(n, 10, 64)
		return i, err == nil
	}
	return 0, false
}

func validEmail(value string) bool {
	value = strings.TrimSpace(value)
	addr, err := mail.ParseAddress(value)
	return err == nil && addr.Address == value && !strings.ContainsAny(value, "\r\n")
}

func httpsURL(value any, base bool) bool {
	raw, ok := value.(string)
	if !ok {
		return false
	}
	u, err := url.ParseRequestURI(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil &&
		!strings.Contains(u.Hostname(), "%") &&
		(!base || (!u.ForceQuery && u.RawQuery == "" && !strings.Contains(raw, "#")))
}

// ValidateConfig checks account settings without reaching external services.
func (t AccountType) ValidateConfig(config map[string]any) error {
	switch t {
	case AccountTelegram, AccountWebhook, AccountSlack:
		return nil
	case AccountEmail:
		if !nonemptyString(config["smtp_host"]) {
			return invalidSetting("config.smtp_host")
		}
		from, _ := config["from"].(string)
		if !validEmail(from) {
			return invalidSetting("config.from")
		}
		if value, exists := config["smtp_port"]; exists {
			if port, ok := integerSetting(value); !ok || port < 1 || port > 65535 {
				return invalidSetting("config.smtp_port")
			}
		}
	case AccountRocketChat:
		if !httpsURL(config["base_url"], true) {
			return invalidSetting("config.base_url")
		}
		if !nonemptyString(config["user_id"]) {
			return invalidSetting("config.user_id")
		}
	default:
		return invalidSetting("accountType")
	}
	return nil
}

// ValidateDestination checks the destination for the account's immutable type.
func (t AccountType) ValidateDestination(destination map[string]any) error {
	switch t {
	case AccountTelegram:
		value := destination["chat_id"]
		if s, ok := value.(string); ok {
			if strings.TrimSpace(s) != "" && strings.TrimSpace(s) != "0" {
				return nil
			}
		} else if n, ok := integerSetting(value); ok && n != 0 {
			return nil
		}
		return invalidSetting("destination.chat_id")
	case AccountEmail:
		recipients := emailRecipients(destination["to"])
		if len(recipients) == 0 {
			return invalidSetting("destination.to")
		}
		for _, recipient := range recipients {
			if !validEmail(recipient) {
				return invalidSetting("destination.to")
			}
		}
	case AccountWebhook:
		if !httpsURL(destination["url"], false) {
			return invalidSetting("destination.url")
		}
	case AccountSlack:
		if channel, ok := destination["channel_id"].(string); !ok || !_slackChannelID.MatchString(channel) {
			return invalidSetting("destination.channel_id")
		}
	case AccountRocketChat:
		if !nonemptyString(destination["room_id"]) {
			return invalidSetting("destination.room_id")
		}
	default:
		return invalidSetting("accountType")
	}
	return nil
}

func emailRecipients(value any) []string {
	switch to := value.(type) {
	case string:
		return strings.Split(to, ",")
	case []string:
		return append([]string(nil), to...)
	case []any:
		recipients := make([]string, 0, len(to))
		for _, v := range to {
			s, ok := v.(string)
			if !ok {
				return nil
			}
			recipients = append(recipients, s)
		}
		return recipients
	default:
		return nil
	}
}
