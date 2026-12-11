// Command relay is the webhook channel of a test stand. Production sends the
// policy server's and the D_audit alerter's webhooks to two independent
// channels outside the stand; here every POST /<channel> is logged and, when
// RELAY_TELEGRAM_BOT_TOKEN_FILE and RELAY_TELEGRAM_CHATS are set, forwarded to
// those Telegram chats. RELAY_FORWARD_CHANNELS limits forwarding to the named
// channels (default: all), so a service that already alerts in Telegram is not
// repeated.
package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

const maxBody = 64 << 10

type relay struct {
	token   string
	chats   []string
	forward map[string]bool // nil: every channel
	client  *http.Client
}

func list(value string) []string {
	var items []string
	for _, item := range strings.Split(value, ",") {
		if item = strings.TrimSpace(item); item != "" {
			items = append(items, item)
		}
	}
	return items
}

func main() {
	r := relay{client: &http.Client{Timeout: 10 * time.Second}}
	if file := os.Getenv("RELAY_TELEGRAM_BOT_TOKEN_FILE"); file != "" {
		raw, err := os.ReadFile(file)
		if err != nil {
			log.Fatalf("read bot token: %v", err)
		}
		r.token = strings.TrimSpace(string(raw))
	}
	r.chats = list(os.Getenv("RELAY_TELEGRAM_CHATS"))
	if channels := list(os.Getenv("RELAY_FORWARD_CHANNELS")); len(channels) > 0 {
		r.forward = map[string]bool{}
		for _, channel := range channels {
			r.forward[channel] = true
		}
	}
	if r.token == "" || len(r.chats) == 0 {
		log.Print("no Telegram bot or chats: alerts are only logged")
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("POST /{channel}", r.handle)
	server := &http.Server{Addr: ":8080", Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}

func (r relay) handle(w http.ResponseWriter, req *http.Request) {
	body, err := io.ReadAll(io.LimitReader(req.Body, maxBody))
	if err != nil {
		http.Error(w, "read body", http.StatusBadRequest)
		return
	}
	channel := req.PathValue("channel")
	text := render(channel, body)
	log.Print(strings.ReplaceAll(text, "\n", " | "))
	w.WriteHeader(http.StatusNoContent)
	if r.token == "" || (r.forward != nil && !r.forward[channel]) {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(req.Context()), 10*time.Second)
	defer cancel()
	for _, chat := range r.chats {
		if err := r.send(ctx, chat, text); err != nil {
			log.Printf("telegram %s: %v", chat, err)
		}
	}
}

// render turns a JSON object into "key: value" lines, keys sorted.
func render(channel string, body []byte) string {
	var fields map[string]any
	if json.Unmarshal(body, &fields) != nil {
		return "[" + channel + "] " + string(body)
	}
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("[" + channel + "]")
	for _, key := range keys {
		fmt.Fprintf(&b, "\n%s: %v", key, fields[key])
	}
	return b.String()
}

func (r relay) send(ctx context.Context, chat, text string) error {
	if len(text) > 4000 {
		text = text[:4000]
	}
	form := url.Values{"chat_id": {chat}, "text": {text}}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.telegram.org/bot"+r.token+"/sendMessage", bytes.NewBufferString(form.Encode()))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := r.client.Do(request)
	if err != nil {
		// The error names the URL with the token; report only the kind.
		return fmt.Errorf("request failed")
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", response.StatusCode)
	}
	return nil
}
