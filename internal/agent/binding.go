package agent

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/zalando/go-keyring"

	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
)

var (
	ErrUnpaired = errors.New("нет сохранённой привязки")
	ErrStorage  = errors.New("системное хранилище удостоверений недоступно")
	ErrPending  = errors.New("ожидается подтверждение администратора")
)

const keyService = "Metapus Agent"

type Secrets interface {
	Load(account string) (string, error)
	Save(account, record string) error
}

// OSSecrets never falls back to a configuration file or an environment
// variable. Provider-specific errors are kept out of logs.
type OSSecrets struct{}

func (OSSecrets) Load(account string) (string, error) {
	value, err := keyring.Get(keyService, account)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", ErrUnpaired
	}
	if err != nil {
		return "", ErrStorage
	}
	return value, nil
}

func (s OSSecrets) Save(account, record string) error {
	if keyring.Set(keyService, account, record) != nil {
		return ErrStorage
	}
	if got, err := s.Load(account); err != nil || got != record {
		return ErrStorage
	}
	return nil
}

// One account per trusted origin and tenant. An edited server address
// selects an empty account instead of forwarding an existing credential.
func (c *Client) Account() string {
	digest := sha256.Sum256([]byte(c.origin + "/" + c.tenant.String()))
	return hex.EncodeToString(digest[:])
}

type binding struct {
	Pairing id.ID  `json:"pairing"`
	Agent   id.ID  `json:"agent"`
	Current string `json:"current"`
	Next    string `json:"next,omitempty"`
}

func freshKey() string {
	var raw [32]byte
	rand.Read(raw[:])
	return base64.RawURLEncoding.EncodeToString(raw[:])
}

func digest(key string) string {
	data, err := base64.RawURLEncoding.Strict().DecodeString(key)
	if err != nil || len(data) != 32 || len(key) != 43 {
		return ""
	}
	sum := sha256.Sum256(data)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func (c *Client) load(v Secrets) (binding, error) {
	raw, err := v.Load(c.Account())
	if err != nil {
		return binding{}, err
	}
	var b binding
	if json.UnmarshalStrict([]byte(raw), &b) != nil || id.IsNil(b.Pairing) || digest(b.Current) == "" || b.Next != "" && digest(b.Next) == "" {
		return binding{}, ErrStorage
	}
	return b, nil
}

// InstallationKey namespaces local emulator state independently of the
// server address. The pairing ID survives restarts and credential rotation.
func (c *Client) InstallationKey(v Secrets) (string, error) {
	b, err := c.load(v)
	if err != nil {
		return "", err
	}
	return id.Compact(b.Pairing), nil
}

func (c *Client) save(v Secrets, b binding) error {
	data, err := json.Marshal(b)
	if err != nil {
		return ErrStorage
	}
	return v.Save(c.Account(), string(data))
}

func (c *Client) Pair(ctx context.Context, v Secrets, pair id.ID, code string) (string, error) {
	if id.IsNil(pair) || digest(code) == "" {
		return "", ErrProtocol
	}
	b, err := c.load(v)
	if err != nil && !errors.Is(err, ErrUnpaired) {
		return "", err
	}
	if err == nil && b.Pairing != pair {
		if b.Next != "" {
			return "", errors.New("завершите ротацию перед новой привязкой")
		}
		_, statusErr := c.status(ctx, v, &b)
		if !errors.Is(statusErr, ErrUnauthorized) {
			if statusErr != nil && !errors.Is(statusErr, ErrPending) {
				return "", statusErr
			}
			return "", errors.New("сначала отзовите предыдущую привязку")
		}
	}
	if b.Pairing != pair {
		b = binding{Pairing: pair, Current: freshKey()}
		if err = c.save(v, b); err != nil {
			return "", err
		}
	} else {
		// A previous POST may have committed even if the response was lost.
		check, err := c.status(ctx, v, &b)
		if !errors.Is(err, ErrUnauthorized) || !id.IsNil(b.Agent) {
			return check, err
		}
	}
	var pending p.EquipmentEnrollment
	err = c.post(ctx, "pair", "Pairing "+pair.String()+"."+code, p.EquipmentPairRequest{SecretDigest: digest(b.Current)}, &pending, 201)
	if err != nil {
		return "", err
	}
	return c.accept(v, &b, pending)
}

func (c *Client) accept(v Secrets, b *binding, r p.EquipmentEnrollment) (string, error) {
	if r.PairingID != b.Pairing || id.IsNil(r.AgentID) || (!id.IsNil(b.Agent) && b.Agent != r.AgentID) ||
		r.CheckID != strings.ToUpper(id.Compact(r.AgentID)[22:]) || (r.Status != "pending" && r.Status != "approved") {
		return "", ErrProtocol
	}
	if b.Agent != r.AgentID {
		b.Agent = r.AgentID
		if err := c.save(v, *b); err != nil {
			return "", err
		}
	}
	if r.Status == "pending" {
		return r.CheckID, ErrPending
	}
	return r.CheckID, nil
}

func (c *Client) status(ctx context.Context, v Secrets, b *binding) (string, error) {
	var r p.EquipmentEnrollment
	err := c.post(ctx, "pairing-status", "Installation "+b.Pairing.String()+"."+b.Current, nil, &r, 200)
	if err != nil {
		return "", err
	}
	return c.accept(v, b, r)
}

func (c *Client) Status(ctx context.Context, v Secrets) (string, error) {
	b, err := c.load(v)
	if err != nil {
		return "", err
	}
	return c.status(ctx, v, &b)
}

func (c *Client) session(ctx context.Context, agent id.ID, key string) (p.EquipmentSession, error) {
	var session p.EquipmentSession
	err := c.post(ctx, "sessions", "Installation "+agent.String()+"."+key, p.EquipmentSessionRequest{ProtocolVersion: p.ProtocolVersion}, &session, 200)
	if err != nil {
		return session, err
	}
	if session.Token == "" || id.IsNil(session.WorkplaceID) || session.Generation < 1 || !session.ExpiresAt.After(time.Now().Add(30*time.Second)) {
		return p.EquipmentSession{}, ErrProtocol
	}
	return session, nil
}

func (c *Client) connect(ctx context.Context, v Secrets) (binding, p.EquipmentSession, error) {
	b, err := c.load(v)
	var session p.EquipmentSession
	if err != nil {
		return b, session, err
	}
	if id.IsNil(b.Agent) {
		if _, err = c.status(ctx, v, &b); err != nil {
			return b, session, err
		}
	}
	if b.Next != "" {
		session, err = c.session(ctx, b.Agent, b.Next)
		if err == nil {
			b.Current, b.Next = b.Next, ""
			return b, session, c.save(v, b)
		}
		if !errors.Is(err, ErrUnauthorized) {
			return b, session, err
		}
	}
	session, err = c.session(ctx, b.Agent, b.Current)
	if err == nil && b.Next != "" {
		b.Next = ""
		err = c.save(v, b)
	}
	return b, session, err
}

// Rotate stages both keys before the server-side transaction. After a
// disconnect, connect tries the staged key first and only uses the old
// one after an explicit denial.
func (c *Client) Rotate(ctx context.Context, v Secrets) error {
	b, session, err := c.connect(ctx, v)
	if err != nil {
		return err
	}
	b.Next = freshKey()
	if err = c.save(v, b); err != nil {
		return err
	}
	err = c.post(ctx, "rotate", "Agent "+session.Token, p.EquipmentRotation{CurrentSecret: b.Current, NextSecretDigest: digest(b.Next)}, nil, 204)
	if err != nil {
		return err
	}
	_, _, err = c.connect(ctx, v)
	return err
}
