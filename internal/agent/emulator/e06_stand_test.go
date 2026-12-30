//go:build integration

package emulator

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/alex-bogatiuk/metapus/internal/agent"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	p "github.com/alex-bogatiuk/metapus/internal/equipmentprotocol"
)

// fileVault is a stand-only agent.Secrets implementation backed by an isolated
// directory so acceptance tests never touch the OS login keychain.
type fileVault struct {
	mu  sync.Mutex
	dir string
}

func (v *fileVault) path(account string) string {
	return filepath.Join(v.dir, "vault-"+account+".json")
}

func (v *fileVault) Load(account string) (string, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	data, err := os.ReadFile(v.path(account))
	if errors.Is(err, os.ErrNotExist) {
		return "", agent.ErrUnpaired
	}
	if err != nil {
		return "", agent.ErrStorage
	}
	return string(data), nil
}

func (v *fileVault) Save(account, record string) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if err := os.MkdirAll(v.dir, 0700); err != nil {
		return agent.ErrStorage
	}
	return os.WriteFile(v.path(account), []byte(record), 0600)
}

func generateStandTLS(dir string) (caPEM []byte, serverCert tls.Certificate, err error) {
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	now := time.Now().UTC()
	caTpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Metapus E06 Isolated Stand CA"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(24 * time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTpl, caTpl, &caKey.PublicKey, caKey)
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	caPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, tls.Certificate{}, err
	}
	if err = os.WriteFile(filepath.Join(dir, "ca.pem"), caPEM, 0600); err != nil {
		return nil, tls.Certificate{}, err
	}

	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	leafTpl := &x509.Certificate{
		SerialNumber: big.NewInt(2),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		DNSNames:     []string{"localhost"},
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTpl, caTpl, &leafKey.PublicKey, caKey)
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	leafKeyDER, err := x509.MarshalECPrivateKey(leafKey)
	if err != nil {
		return nil, tls.Certificate{}, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: leafKeyDER})
	serverCert, err = tls.X509KeyPair(certPEM, keyPEM)
	return caPEM, serverCert, err
}

// TestE06StandProxy runs an isolated TLS 1.2+ reverse proxy for E06 manual/live
// acceptance when METAPUS_E06_STAND_MODE=proxy. No-op during normal go test runs.
func TestE06StandProxy(t *testing.T) {
	if os.Getenv("METAPUS_E06_STAND_MODE") != "proxy" {
		return
	}
	listen := os.Getenv("METAPUS_E06_PROXY_LISTEN")
	upstreamRaw := os.Getenv("METAPUS_E06_PROXY_UPSTREAM")
	dir := os.Getenv("METAPUS_E06_STAND_DIR")
	if listen == "" || upstreamRaw == "" || dir == "" {
		t.Fatal("missing METAPUS_E06_PROXY_LISTEN / UPSTREAM / STAND_DIR")
	}
	upstream, err := url.Parse(upstreamRaw)
	if err != nil {
		t.Fatal(err)
	}
	_, cert, err := generateStandTLS(dir)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(upstream)
	proxy.Transport = &http.Transport{
		ResponseHeaderTimeout: 60 * time.Second,
		IdleConnTimeout:       90 * time.Second,
	}
	srv := &http.Server{
		Addr:      listen,
		Handler:   proxy,
		TLSConfig: &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12},
	}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		t.Fatal(err)
	}
	tlsLn := tls.NewListener(ln, srv.TLSConfig)
	fmt.Printf("E06_PROXY_READY https://%s -> %s ca=%s\n", listen, upstreamRaw, filepath.Join(dir, "ca.pem"))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdownCtx)
	}()
	if err := srv.Serve(tlsLn); err != nil && !errors.Is(err, http.ErrServerClosed) {
		t.Fatal(err)
	}
}

type standControlRequest struct {
	DelayMs     int    `json:"delayMs"`
	StatusState string `json:"statusState"`
	Refuse      bool   `json:"refuse"`
	Disconnect  bool   `json:"disconnect"`
	LostReply   bool   `json:"lostReply"`
	Ports       string `json:"ports"` // "default", "empty", "printer-only", "replaced"
}

// TestE06StandAgent runs the real Metapus Agent client/runtime/emulator against
// the isolated stand CA and isolated file vault when METAPUS_E06_STAND_MODE is
// one of: pair, status, console. No-op during normal go test runs.
func TestE06StandAgent(t *testing.T) {
	action := os.Getenv("METAPUS_E06_STAND_MODE")
	if action != "pair" && action != "status" && action != "console" {
		return
	}
	origin := os.Getenv("METAPUS_E06_AGENT_SERVER")
	tenantRaw := os.Getenv("METAPUS_E06_AGENT_TENANT")
	caFile := os.Getenv("METAPUS_E06_AGENT_CA")
	stateDir := os.Getenv("METAPUS_E06_AGENT_STATE")
	tid, err := id.Parse(tenantRaw)
	if err != nil {
		t.Fatalf("invalid tenant UUID: %v", err)
	}
	caPEM, err := os.ReadFile(caFile)
	if err != nil {
		t.Fatalf("read CA: %v", err)
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(caPEM) {
		t.Fatal("invalid CA PEM")
	}
	api, err := agent.NewClient(origin, tid, roots)
	if err != nil {
		t.Fatalf("new agent client: %v", err)
	}
	defer api.Close()
	vault := &fileVault{dir: stateDir}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch action {
	case "pair":
		pairID, err := id.Parse(os.Getenv("METAPUS_E06_AGENT_PAIRING"))
		if err != nil {
			t.Fatalf("invalid pairing UUID: %v", err)
		}
		raw, err := io.ReadAll(io.LimitReader(os.Stdin, 128))
		if err != nil {
			t.Fatalf("read pairing code from stdin: %v", err)
		}
		check, err := api.Pair(ctx, vault, pairID, strings.TrimSpace(string(raw)))
		if errors.Is(err, agent.ErrPending) {
			fmt.Println("Сверьте с администратором", check)
			return
		}
		if err != nil {
			t.Fatalf("pair failed: %v", err)
		}
		fmt.Println("Установка подтверждена", check)
	case "status":
		check, err := api.Status(ctx, vault)
		if errors.Is(err, agent.ErrPending) {
			fmt.Println("Сверьте с администратором", check)
			return
		}
		if err != nil {
			t.Fatalf("status failed: %v", err)
		}
		fmt.Println("Установка подтверждена", check)
	case "console":
		key, err := api.InstallationKey(vault)
		if err != nil {
			t.Fatalf("load installation key: %v", err)
		}
		var initialDelay time.Duration
		if rawDelay := os.Getenv("METAPUS_E06_AGENT_DELAY"); rawDelay != "" {
			initialDelay, err = time.ParseDuration(rawDelay)
			if err != nil {
				t.Fatalf("invalid delay: %v", err)
			}
		}
		bench := New(filepath.Join(stateDir, "emulator", key), key, Mode{
			Delay:       initialDelay,
			StatusState: os.Getenv("METAPUS_E06_AGENT_STATUS_STATE"),
		})
		if os.Getenv("METAPUS_E06_AGENT_PORTS") == "empty" {
			bench.SetPorts(map[string]agent.Identity{})
		}
		if ctrlAddr := os.Getenv("METAPUS_E06_AGENT_CTRL"); ctrlAddr != "" {
			mux := http.NewServeMux()
			mux.HandleFunc("/mode", func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost {
					w.WriteHeader(http.StatusMethodNotAllowed)
					return
				}
				body, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
				var req standControlRequest
				if json.UnmarshalStrict(body, &req) != nil {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				bench.SetMode(Mode{
					Delay:       time.Duration(req.DelayMs) * time.Millisecond,
					StatusState: req.StatusState,
					Refuse:      req.Refuse,
					Disconnect:  req.Disconnect,
					LostReply:   req.LostReply,
				})
				switch req.Ports {
				case "empty":
					bench.SetPorts(map[string]agent.Identity{})
				case "printer-only":
					bench.SetPorts(map[string]agent.Identity{
						PrinterPort: {HardwareID: key + "-printer", Adapter: p.EmulatedPrinter, Version: 1},
					})
				case "replaced":
					bench.SetPorts(map[string]agent.Identity{
						PrinterPort:  {HardwareID: key + "-printer-replaced", Adapter: p.EmulatedPrinter, Version: 1},
						RegisterPort: {HardwareID: key + "-register", Adapter: p.EmulatedRegister, Version: 1},
					})
				case "default":
					bench.SetPorts(map[string]agent.Identity{
						PrinterPort:  {HardwareID: key + "-printer", Adapter: p.EmulatedPrinter, Version: 1},
						RegisterPort: {HardwareID: key + "-register", Adapter: p.EmulatedRegister, Version: 1},
					})
				}
				w.WriteHeader(http.StatusNoContent)
			})
			ctrlSrv := &http.Server{Addr: ctrlAddr, Handler: mux}
			go func() {
				<-ctx.Done()
				_ = ctrlSrv.Close()
			}()
			go func() { _ = ctrlSrv.ListenAndServe() }()
		}
		runner := agent.Runtime{
			StateDir: stateDir,
			API:      api,
			Secrets:  vault,
			Adapters: []agent.Adapter{bench},
			Report:   func(s string) { fmt.Println(s) },
		}
		if err := runner.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
			t.Fatalf("agent console error: %v", err)
		}
	}
}
