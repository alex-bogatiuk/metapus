package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/v2"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"
)

// Usage, inside the D_audit account:
//
//	tail -F /audit/vault-audit.log | alerter -config thresholds.json \
//	  -ps-journal /audit/ps-journal.log \
//	  -channel https://alerts-one.example/hook -channel https://alerts-two.example/hook
//
// Every alert goes to every channel; at least two channels outside the
// policy server's mail provider are required.
func main() {
	var channels multiFlag
	configPath := flag.String("config", "", "thresholds and maintenance windows (JSON)")
	journal := flag.String("ps-journal", "", "policy-server journal file; its modification time is the PS heartbeat")
	flag.Var(&channels, "channel", "webhook URL for alerts; give at least two")
	flag.Parse()
	if len(channels) < 2 || *journal == "" {
		log.Fatal("need -ps-journal and at least two -channel webhooks")
	}
	var config Config
	if *configPath != "" {
		raw, err := os.ReadFile(*configPath)
		if err != nil {
			log.Fatal(err)
		}
		if err := json.Unmarshal(raw, &config); err != nil {
			log.Fatalf("config: %v", err)
		}
	}
	client := &http.Client{Timeout: 10 * time.Second}
	alerter := NewAlerter(config, func(alert Alert) { deliver(client, channels, alert) }, time.Now().UTC())

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if info, err := os.Stat(*journal); err == nil {
					alerter.Heartbeat(info.ModTime().UTC())
				}
				alerter.Watchdog(time.Now().UTC())
			}
		}
	}()
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 1<<20), 16<<20)
	for scanner.Scan() {
		if err := alerter.Line(scanner.Bytes(), time.Now().UTC()); err != nil {
			log.Print(err)
		}
	}
	if err := scanner.Err(); err != nil {
		log.Fatal(err)
	}
}

func deliver(client *http.Client, channels []string, alert Alert) {
	payload, err := json.Marshal(alert)
	if err != nil {
		log.Print(err)
		return
	}
	log.Printf("%s %s %s", alert.Severity, alert.Tenant, alert.Message)
	for _, channel := range channels {
		response, err := client.Post(channel, "application/json", bytes.NewReader(payload))
		if err != nil {
			log.Printf("channel failed: %v", err)
			continue
		}
		_ = response.Body.Close()
		if response.StatusCode >= 300 {
			log.Printf("channel returned %d", response.StatusCode)
		}
	}
}

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }
