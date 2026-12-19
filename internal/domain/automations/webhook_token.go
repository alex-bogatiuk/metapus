package automations

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"time"
)

const WebhookAggregate = "automation_webhook"

type WebhookCredential struct {
	TriggerType TriggerType
	IsActive    bool
	Hash        []byte
}

type WebhookToken struct {
	Token    string    `json:"token"`
	IssuedAt time.Time `json:"issuedAt"`
}

func GenerateWebhookToken() (string, [sha256.Size]byte) {
	var entropy [32]byte
	rand.Read(entropy[:])
	token := "mwh_" + base64.RawURLEncoding.EncodeToString(entropy[:])
	return token, sha256.Sum256([]byte(token))
}

func VerifyWebhookToken(token string, hash []byte) bool {
	actual := sha256.Sum256([]byte(token))
	var expected [sha256.Size]byte
	copy(expected[:], hash)
	matched := subtle.ConstantTimeCompare(actual[:], expected[:])
	return matched == 1 && len(hash) == sha256.Size && token != ""
}
