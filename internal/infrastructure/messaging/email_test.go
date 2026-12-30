package messaging

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/internal/infrastructure/automation/delivery"
)

type fakeSMTPServer struct {
	addr     string
	certFile string
	ln       net.Listener
	mu       sync.Mutex
	received []string
	mode     string // "ok", "reject_rcpt", "reject_data", "drop_after_data"
}

func startFakeSMTP(t *testing.T, mode string) *fakeSMTPServer {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:              []string{"localhost"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	require.NoError(t, err)
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(priv)
	require.NoError(t, err)
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	tlsCert, err := tls.X509KeyPair(certPEM, keyPEM)
	require.NoError(t, err)

	certPath := filepath.Join(t.TempDir(), "smtp-ca.pem")
	require.NoError(t, os.WriteFile(certPath, certPEM, 0o600))

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	s := &fakeSMTPServer{addr: ln.Addr().String(), certFile: certPath, ln: ln, mode: mode}
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		tlsCfg := &tls.Config{Certificates: []tls.Certificate{tlsCert}, MinVersion: tls.VersionTLS12}
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go s.handle(conn, tlsCfg)
		}
	}()
	return s
}

func (s *fakeSMTPServer) handle(conn net.Conn, tlsCfg *tls.Config) {
	defer func() { _ = conn.Close() }()
	w := bufio.NewWriter(conn)
	r := bufio.NewReader(conn)
	writeLine := func(line string) bool {
		if _, err := fmt.Fprintf(w, "%s\r\n", line); err != nil {
			return false
		}
		return w.Flush() == nil
	}
	if !writeLine("220 localhost ESMTP test") {
		return
	}
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		upper := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(upper, "EHLO"), strings.HasPrefix(upper, "HELO"):
			if !writeLine("250-localhost") || !writeLine("250-STARTTLS") || !writeLine("250 OK") {
				return
			}
		case upper == "STARTTLS":
			if !writeLine("220 Ready to start TLS") {
				return
			}
			tlsConn := tls.Server(conn, tlsCfg)
			if err := tlsConn.Handshake(); err != nil {
				return
			}
			conn = tlsConn
			r = bufio.NewReader(conn)
			w = bufio.NewWriter(conn)
		case strings.HasPrefix(upper, "MAIL FROM:"):
			if !writeLine("250 OK") {
				return
			}
		case strings.HasPrefix(upper, "RCPT TO:"):
			if s.mode == "reject_rcpt" {
				_ = writeLine("550 5.1.1 User unknown")
				return
			}
			if !writeLine("250 OK") {
				return
			}
		case upper == "DATA":
			if !writeLine("354 Start mail input") {
				return
			}
			var body strings.Builder
			for {
				dataLine, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if dataLine == ".\r\n" || dataLine == ".\n" {
					break
				}
				body.WriteString(dataLine)
			}
			if s.mode == "reject_data" {
				_ = writeLine("451 4.7.1 Try again later")
				return
			}
			s.mu.Lock()
			s.received = append(s.received, body.String())
			s.mu.Unlock()
			if s.mode == "drop_after_data" {
				return // drop TCP connection before 250 OK -> SMTPUnknown
			}
			if !writeLine("250 2.0.0 OK queued") {
				return
			}
		case upper == "QUIT":
			_ = writeLine("221 Bye")
			return
		default:
			if !writeLine("250 OK") {
				return
			}
		}
	}
}

func TestSendSMTPDetailedOutcomes(t *testing.T) {
	tests := []struct {
		name        string
		mode        string
		wantOutcome delivery.SMTPOutcome
		wantErr     bool
		wantCount   int
	}{
		{name: "delivered via STARTTLS", mode: "ok", wantOutcome: delivery.SMTPSent, wantErr: false, wantCount: 1},
		{name: "rejected before DATA", mode: "reject_rcpt", wantOutcome: delivery.SMTPFailedBeforeSend, wantErr: true, wantCount: 0},
		{name: "rejected at DATA close", mode: "reject_data", wantOutcome: delivery.SMTPFailedBeforeSend, wantErr: true, wantCount: 0},
		{name: "connection dropped awaiting DATA ack", mode: "drop_after_data", wantOutcome: delivery.SMTPUnknown, wantErr: true, wantCount: 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := startFakeSMTP(t, tt.mode)
			t.Setenv("SSL_CERT_FILE", srv.certFile)

			host, port, err := net.SplitHostPort(srv.addr)
			require.NoError(t, err)

			raw := delivery.BuildPlainEmailMessage("service@sto.local", []string{"client@example.com"}, "Напоминание о визите", "Ждём вас 16 апреля в 14:00.")
			outcome, err := delivery.SendSMTPDetailed(context.Background(), host, port, "service@sto.local", "", []string{"client@example.com"}, raw)
			require.Equal(t, tt.wantOutcome, outcome)
			if tt.wantErr {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			srv.mu.Lock()
			gotCount := len(srv.received)
			srv.mu.Unlock()
			require.Equal(t, tt.wantCount, gotCount)
		})
	}
}

func TestSafeSMTPErrorNeverLeaksPII(t *testing.T) {
	rawErr := fmt.Errorf("smtp rcpt: 550 user secret.client@example.com rejected")
	safe := safeSMTPError(rawErr, false)
	require.NotContains(t, safe, "secret.client@example.com")
	require.Contains(t, safe, "отклонил адрес получателя")
}
