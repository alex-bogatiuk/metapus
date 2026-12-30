//go:build integration

package content_test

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
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/alex-bogatiuk/metapus/configurations/automotive/content"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/reminder"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/domain/service_analytics"
	"github.com/alex-bogatiuk/metapus/configurations/automotive/infrastructure/storage/postgres/reminder_repo"
	trade "github.com/alex-bogatiuk/metapus/configurations/trade/content"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/configuration"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/http/handlers"
	v1 "github.com/alex-bogatiuk/metapus/pkg/sdk/http/v1"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/json"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
	pgnumerator "github.com/alex-bogatiuk/metapus/pkg/sdk/postgres/numerator"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/posting"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/printing/render"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/registry"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/sdktest"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/secretbox"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security_profile"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/types"
)

const (
	_a16RemindersPath = "/processings/" + content.ServiceReminders + "/commands/"
	_a16EventsPath    = "/processings/customer_events/commands/"
	_a16DossierPath   = "/processings/client_dossier/commands/"
	_a16RecsPath      = "/processings/car_recommendations/commands/"

	_a16StateAccepted  = "01960000-0000-7000-8000-000000000101"
	_a16StateWorking   = "01960000-0000-7000-8000-000000000102"
	_a16StateCompleted = "01960000-0000-7000-8000-000000000103"
	_a16StateClosed    = "01960000-0000-7000-8000-000000000104"

	_a16RepairKindExpress = "01960000-0000-7000-8000-000000000201"
	_a16RepairKindTO      = "01960000-0000-7000-8000-000000000203"
)

type a16CapturedMail struct {
	From string
	Rcpt string
	Body string
}

type a16TestSMTP struct {
	addr     string
	certFile string
	ln       net.Listener

	mu       sync.Mutex
	mode     string // "ok", "reject_rcpt", "drop_after_data"
	received []a16CapturedMail
}

func startA16SMTP(t *testing.T) *a16TestSMTP {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(24 * time.Hour),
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

	certPath := filepath.Join(t.TempDir(), "a16-smtp-ca.pem")
	require.NoError(t, os.WriteFile(certPath, certPEM, 0o600))
	t.Setenv("SSL_CERT_FILE", certPath)
	t.Setenv("AUTOMATION_ENCRYPTION_KEY", "0123456789abcdef0123456789abcdef")

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	s := &a16TestSMTP{addr: ln.Addr().String(), certFile: certPath, ln: ln, mode: "ok"}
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

func (s *a16TestSMTP) setMode(mode string) {
	s.mu.Lock()
	s.mode = mode
	s.mu.Unlock()
}

func (s *a16TestSMTP) mails() []a16CapturedMail {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]a16CapturedMail, len(s.received))
	copy(out, s.received)
	return out
}

func (s *a16TestSMTP) reset() {
	s.mu.Lock()
	s.received = nil
	s.mu.Unlock()
}

func (s *a16TestSMTP) handle(conn net.Conn, tlsCfg *tls.Config) {
	defer func() { _ = conn.Close() }()
	w := bufio.NewWriter(conn)
	r := bufio.NewReader(conn)
	writeLine := func(line string) bool {
		if _, err := fmt.Fprintf(w, "%s\r\n", line); err != nil {
			return false
		}
		return w.Flush() == nil
	}
	if !writeLine("220 localhost ESMTP a16-test") {
		return
	}
	var from, rcpt string
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		upper := strings.ToUpper(strings.TrimSpace(line))
		s.mu.Lock()
		mode := s.mode
		s.mu.Unlock()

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
			from = strings.TrimSpace(line[len("MAIL FROM:"):])
			if !writeLine("250 OK") {
				return
			}
		case strings.HasPrefix(upper, "RCPT TO:"):
			rcpt = strings.TrimSpace(line[len("RCPT TO:"):])
			if mode == "reject_rcpt" {
				_ = writeLine("550 5.1.1 Mailbox unavailable")
				return
			}
			if !writeLine("250 OK") {
				return
			}
		case upper == "DATA":
			if !writeLine("354 End data with <CR><LF>.<CR><LF>") {
				return
			}
			var body strings.Builder
			for {
				dl, err := r.ReadString('\n')
				if err != nil {
					return
				}
				if dl == ".\r\n" || dl == ".\n" {
					break
				}
				body.WriteString(dl)
			}
			s.mu.Lock()
			s.received = append(s.received, a16CapturedMail{From: from, Rcpt: rcpt, Body: body.String()})
			s.mu.Unlock()
			if mode == "drop_after_data" {
				return
			}
			if !writeLine("250 2.0.0 OK") {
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

type a16Env struct {
	t            *testing.T
	db           *sdktest.Tenant
	reg          *v1.FactoryRegistry
	smtp         *a16TestSMTP
	emailAccID   id.ID
	organization id.ID
	warehouse    id.ID
	currency     id.ID
	customer     id.ID
	car          id.ID
	advisor      id.ID
	serviceItem  id.ID
	brakesItem   id.ID
	diagItem     id.ID
	dept         id.ID
	shop         id.ID
	bay1         id.ID
	bay2         id.ID
	schedule     id.ID
	post1        string
	post2        string
	msk          *time.Location
	clockMu      sync.RWMutex
	clock        time.Time
	admin        func(method, path, body string) (int, map[string]any)
	manager      func(method, path, body string) (int, map[string]any)
	accountant   func(method, path, body string) (int, map[string]any)
	mechanic     func(method, path, body string) (int, map[string]any)
	engine       *content.ReminderEngine
}

func openA16(t *testing.T) *a16Env {
	t.Helper()
	msk, err := time.LoadLocation("Europe/Moscow")
	require.NoError(t, err)
	smtpSrv := startA16SMTP(t)

	db := sdktest.NewTenant(t, content.Automotive())
	ctx := db.AdminContext()
	customer, currency, warehouse, _ := seedCustomerOrderRefs(t, db)
	e := &a16Env{
		t:           t,
		db:          db,
		smtp:        smtpSrv,
		currency:    currency,
		warehouse:   warehouse,
		customer:    customer,
		car:         id.New(),
		advisor:     id.New(),
		serviceItem: id.New(),
		brakesItem:  id.New(),
		diagItem:    id.New(),
		dept:        id.New(),
		shop:        id.New(),
		bay1:        id.New(),
		bay2:        id.New(),
		schedule:    id.New(),
		msk:         msk,
		clock:       time.Date(2026, 4, 10, 10, 0, 0, 0, msk).UTC(),
	}
	require.NoError(t, db.Pool.QueryRow(ctx, `SELECT id FROM cat_organizations WHERE is_default`).Scan(&e.organization))
	e.exec(`UPDATE cat_currencies SET is_base = TRUE WHERE id = $1`, e.currency)
	e.exec(`UPDATE cat_counterparties SET name = 'Клиент Тестов', phone = '+79008120123', email = 'visit.client@example.test' WHERE id = $1`, e.customer)
	e.exec(`INSERT INTO cat_vehicles(id,code,name,proprietor_id,mileage,vin,plate) VALUES($1,'V1','VW Golf VII',$2,45000,'WVWZZZ1JZXW000101','А101АА77')`, e.car, e.customer)
	e.exec(`INSERT INTO cat_items(id,code,name,kind,unit) VALUES($1,'SVC-1','Плановое ТО','service','усл.'),($2,'BRK-1','Замена тормозных колодок','service','усл.'),($3,'DGN-1','Диагностика подвески','service','усл.')`,
		e.serviceItem, e.brakesItem, e.diagItem)
	e.exec(`INSERT INTO cat_employees(id,code,name) VALUES($1,'ADV-1','Мастер Петров')`, e.advisor)
	e.exec(`INSERT INTO cat_departments(id,code,name) VALUES($1,'D-1','СТО Север')`, e.dept)
	e.exec(`INSERT INTO cat_workshops(id,code,name,owner_id) VALUES($1,'W-1','Слесарный цех',$2)`, e.shop, e.dept)
	e.exec(`INSERT INTO cat_service_bays(id,code,name,owner_id) VALUES($1,'B-1','Пост 1',$3),($2,'B-2','Пост 2',$3)`, e.bay1, e.bay2, e.shop)
	e.exec(`INSERT INTO cat_work_schedules(id,code,name,time_zone,cycle_days,anchor_date) VALUES($1,'SCH-1','Ежедневно','Europe/Moscow',7,'2026-01-05')`, e.schedule)
	for d := 1; d <= 7; d++ {
		e.exec(`INSERT INTO reg_schedule_shifts VALUES($1,$2,'1','08:00','20:00','13:00','14:00')`, e.schedule, fmt.Sprint(d))
	}

	e.emailAccID = e.insertEmailAccount("СТО Почта", "service@sto.local", true)

	stack, err := sdktest.Assemble(content.Automotive())
	require.NoError(t, err)
	e.reg = sdktest.Compose(stack)

	e.admin = e.serveAs(db.AdminContext())
	e.setOption("work_orders", true)
	e.setOption("auto_service", true)
	e.setOption("resource_scheduling", true)

	e.manager = e.asRole(registry.RoleManager, nil, nil)
	e.accountant = e.asRole(registry.RoleAccountant, nil, nil)
	e.mechanic = e.asRole(content.RoleMechanic, nil, nil)

	p1 := send(t, e.admin, 201, http.MethodPost, "/all/catalog/resources", fields{
		"code": "RES-P1", "name": "Пост 1", "kind": "workplace",
		"organizationId": e.organization, "scheduleId": e.schedule, "capacity": 1, "active": true,
		"departmentId": e.dept, "workshopId": e.shop, "serviceBayId": e.bay1,
	})
	e.post1 = p1["id"].(string)
	p2 := send(t, e.admin, 201, http.MethodPost, "/all/catalog/resources", fields{
		"code": "RES-P2", "name": "Пост 2", "kind": "workplace",
		"organizationId": e.organization, "scheduleId": e.schedule, "capacity": 1, "active": true,
		"departmentId": e.dept, "workshopId": e.shop, "serviceBayId": e.bay2,
	})
	e.post2 = p2["id"].(string)

	optionEnabled := func(key string) func(context.Context) (bool, error) {
		return func(ctx context.Context) (bool, error) {
			var enabled bool
			err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).QueryRow(ctx,
				`SELECT enabled FROM sys_functional_options WHERE key = $1`, key,
			).Scan(&enabled)
			if err != nil {
				return false, nil
			}
			return enabled, nil
		}
	}
	e.engine = content.NewReminderEngine(
		optionEnabled(content.AutoService.Key()),
		optionEnabled(trade.ResourceScheduling.Key()),
	)
	e.engine.Now = func() time.Time {
		e.clockMu.RLock()
		defer e.clockMu.RUnlock()
		return e.clock
	}
	return e
}

func (e *a16Env) setClock(at time.Time) {
	e.clockMu.Lock()
	e.clock = at.UTC()
	e.clockMu.Unlock()
}

func (e *a16Env) sysCtx() context.Context {
	e.t.Helper()
	ctx := security.WithSystemScope(e.db.AdminContext())
	ctx = appctx.WithUser(ctx, nil)
	bound, err := e.reg.FieldOptions().Bind(ctx)
	require.NoError(e.t, err)
	return bound
}

func (e *a16Env) exec(query string, args ...any) {
	e.t.Helper()
	_, err := e.db.Pool.Exec(e.db.AdminContext(), query, args...)
	require.NoError(e.t, err)
}

func (e *a16Env) setOption(key string, enabled bool) {
	e.t.Helper()
	st, body := e.admin(http.MethodPut, "/options/"+key, fmt.Sprintf(`{"enabled":%t}`, enabled))
	require.Equal(e.t, 200, st, "option %s: %v", key, body)
}

func (e *a16Env) insertEmailAccount(name, from string, active bool) id.ID {
	e.t.Helper()
	host, port, err := net.SplitHostPort(e.smtp.addr)
	require.NoError(e.t, err)
	cfgJSON, err := json.Marshal(map[string]any{
		"smtp_host": host,
		"smtp_port": port,
		"from":      from,
	})
	require.NoError(e.t, err)
	credEnc, err := secretbox.Seal([]byte(""))
	require.NoError(e.t, err)
	accID := id.New()
	e.exec(`INSERT INTO sys_automation_accounts (id, name, account_type, config, credentials_enc, is_active, status, created_at, updated_at)
		VALUES ($1, $2, 'email', $3::jsonb, $4, $5, 'active', NOW(), NOW())`,
		accID, name, string(cfgJSON), credEnc, active)
	return accID
}

func (e *a16Env) asRole(role string, fieldPolicies map[string]*security.FieldPolicy, rules []security.PolicyRule) func(string, string, string) (int, map[string]any) {
	e.t.Helper()
	var permissions []string
	require.NoError(e.t, e.db.Pool.QueryRow(e.db.AdminContext(),
		`SELECT COALESCE(array_agg(p.code), ARRAY[]::text[]) FROM auth_roles r
		 JOIN auth_role_permissions rp ON rp.role_id = r.id
		 JOIN auth_permissions p ON p.id = rp.permission_id
		 WHERE r.code = $1`, role).Scan(&permissions))
	ctx := e.db.Context(appctx.UserContext{
		UserID:      id.New().String(),
		Roles:       []string{role},
		Permissions: permissions,
	})
	if fieldPolicies != nil {
		ctx = sdktest.WithFieldPolicies(ctx, fieldPolicies)
	}
	if len(rules) > 0 {
		ctx = sdktest.WithPolicyRules(ctx, rules)
	}
	return e.serveAs(ctx)
}

func (e *a16Env) serveAs(user context.Context) func(method, path, body string) (int, map[string]any) {
	e.t.Helper()
	gin.SetMode(gin.TestMode)
	stack, err := sdktest.Assemble(content.Automotive())
	require.NoError(e.t, err)
	reg := sdktest.Compose(stack)
	engine := posting.NewEngine()
	providers := v1.InstallRegisters(engine, reg)
	server, err := stack.Server(e.db.AdminContext(), configuration.ServerEnv{})
	require.NoError(e.t, err)
	for _, module := range server.PostingModules {
		providers = append(providers, module.InstallPosting(engine)...)
	}
	metaReg := sdktest.BuildReadRegistry(reg)
	policies, err := sdktest.NewPolicyEngine()
	require.NoError(e.t, err)
	e.t.Cleanup(policies.Stop)
	reads := sdktest.NewAuthorizedReadService(metaReg, policies)
	permissions := make(map[string]struct{})
	if u := appctx.GetUser(user); u != nil {
		for _, p := range u.Permissions {
			permissions[p] = struct{}{}
		}
	}

	router := gin.New()
	router.Use(sdktest.ErrorHandler(), func(c *gin.Context) {
		bound, err := reg.FieldOptions().Bind(user)
		if err != nil {
			_ = c.Error(err)
			c.Abort()
			return
		}
		bound = sdktest.WithReadService(bound, reads)
		c.Request = c.Request.WithContext(bound)
		c.Set("permissions_set", permissions)
		c.Next()
	}, sdktest.ErrorHandler())

	sdktest.EntityRoutes(router.Group("/all"), reg, metaReg, policies)
	sdktest.ReportRoutes(router.Group("/reports"), reg, metaReg, policies)
	sdktest.RegisterProcessingRoutes(router.Group(""), reg, nil, nil)
	for _, route := range sdktest.NewRouter(reg).Routes() {
		if path := strings.TrimPrefix(route.Path, "/api/v1"); strings.HasPrefix(path, "/options") || strings.HasPrefix(path, "/catalog/resources") {
			router.Handle(route.Method, path, route.HandlerFunc)
		}
	}
	forms := printing.NewPrintFormRegistry()
	renderer, err := render.NewRenderer()
	require.NoError(e.t, err)
	refResolver := sdktest.NewRefResolverRepo(metaReg)
	for _, register := range reg.AccumulationRegisters() {
		register.BindNames(refResolver)
	}
	deps := v1.DocumentDeps{
		PrintRenderer:       renderer,
		PrintRegistry:       forms,
		PolicyEngine:        policies,
		BaseHandler:         handlers.NewBaseHandler(),
		Numerator:           pgnumerator.New(),
		EventWriter:         postgres.NewEventLogRepo(),
		PostingEngine:       engine,
		MovementProviders:   providers,
		MovementRefResolver: refResolver,
	}
	for _, document := range reg.Documents() {
		if provider, ok := document.(interface {
			PrintForms() []printing.PrintFormDef
		}); ok {
			for _, form := range provider.PrintForms() {
				forms.Register(document.EntityDefinition().Key, form)
			}
		}
		sdktest.RegisterDocumentRoutes(router.Group("/document/"+document.RoutePrefix()),
			document.Build(deps), document.Permission(), document.(v1.DocumentCapabilitiesProvider).DocumentCapabilities())
	}

	return func(method, path, body string) (int, map[string]any) {
		e.t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Idempotency-Key", id.New().String())
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		var out map[string]any
		if rec.Body.Len() > 0 {
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
				out = map[string]any{"raw": rec.Body.String()}
			}
		}
		return rec.Code, out
	}
}

func (e *a16Env) setContact(orgID, customerID id.ID, email, preferred, emailConsent string) {
	e.t.Helper()
	existing := send(e.t, e.manager, 200, http.MethodPost, _a16EventsPath+"contacts/preview", fields{
		"organizationId": orgID,
		"customerId":     customerID,
	})["data"].([]any)
	var contactID string
	version := 0
	for _, item := range existing {
		m := item.(fields)
		if m["principal"] == true {
			contactID = fmt.Sprint(m["id"])
			version = int(m["version"].(float64))
			break
		}
	}
	editPayload := fields{
		"organizationId": orgID,
		"customerId":     customerID,
		"principal":      true,
		"action":         "edit",
		"email":          email,
	}
	if contactID != "" {
		editPayload["contactId"] = contactID
		editPayload["version"] = version
	}
	res := send(e.t, e.manager, 200, http.MethodPost, _a16EventsPath+"contacts/run", editPayload)
	contactID = fmt.Sprint(res["result"].(fields)["data"].(fields)["id"])
	version++
	if preferred != "" {
		send(e.t, e.manager, 200, http.MethodPost, _a16EventsPath+"contacts/run", fields{
			"organizationId": orgID,
			"customerId":     customerID,
			"contactId":      contactID,
			"version":        version,
			"action":         "prefer",
			"channel":        preferred,
		})
		version++
	}
	if emailConsent != "" {
		send(e.t, e.manager, 200, http.MethodPost, _a16EventsPath+"contacts/run", fields{
			"organizationId": orgID,
			"customerId":     customerID,
			"contactId":      contactID,
			"version":        version,
			"action":         "consent",
			"channel":        "email",
			"decision":       emailConsent,
		})
	}
}

func (e *a16Env) saveRule(params fields) id.ID {
	e.t.Helper()
	res := send(e.t, e.manager, 200, http.MethodPost, _a16RemindersPath+"save_rule/run", params)
	data := res["result"].(fields)["data"].(fields)
	ruleID, err := id.Parse(data["id"].(string))
	require.NoError(e.t, err)
	return ruleID
}

func (e *a16Env) insertBooking(orgID, customerID, vehicleID id.ID, number string, startsAt, endsAt time.Time, status, cancelReason string) id.ID {
	e.t.Helper()
	bookingID := id.New()
	lineID := id.New()
	e.exec(`INSERT INTO doc_resource_bookings
		(id, number, date, organization_id, customer_id, status, starts_at, ends_at, time_zone, cancel_reason, posted, deletion_mark, version, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'Europe/Moscow', $9, TRUE, FALSE, 1, $3, $3)`,
		bookingID, number, startsAt.Add(-48*time.Hour), orgID, customerID, status, startsAt, endsAt, cancelReason)
	e.exec(`INSERT INTO doc_resource_bookings__allocations (line_id, document_id, line_no, resource_id, starts_at, ends_at)
		VALUES ($1, $2, 1, $3, $4, $5)`,
		lineID, bookingID, e.post1, startsAt, endsAt)
	e.exec(`INSERT INTO doc_resource_bookings__automotive (id, vehicle_id, advisor_id, phone, model, client_name)
		VALUES ($1, $2, $3, '+79008120123', 'VW Golf VII', 'Клиент Тестов')`,
		bookingID, vehicleID, e.advisor)
	return bookingID
}

func (e *a16Env) insertWorkOrder(orgID, customerID, vehicleID id.ID, number string, date time.Time, stateID, repairKindID string, posted bool, repairReqID *id.ID) id.ID {
	e.t.Helper()
	woID := id.New()
	status := "in_progress"
	switch stateID {
	case _a16StateCompleted:
		status = "completed"
	case _a16StateClosed:
		status = "closed"
	}
	var reqType *string
	if repairReqID != nil {
		rt := "RepairRequest"
		reqType = &rt
	}
	e.exec(`INSERT INTO doc_work_orders
		(id, number, date, organization_id, customer_id, warehouse_id, currency_id, state_id, status, posted, deletion_mark, version, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, FALSE, 1, $3, $3)`,
		woID, number, date, orgID, customerID, e.warehouse, e.currency, stateID, status, posted)
	e.exec(`INSERT INTO doc_work_orders__automotive (id, vehicle_id, advisor_id, repair_kind_id, repair_request_type, repair_request_id, mileage)
		VALUES ($1, $2, $3, $4, $5, $6, 46000)`,
		woID, vehicleID, e.advisor, repairKindID, reqType, repairReqID)
	return woID
}

func (e *a16Env) setLostClientDays(days int) {
	e.t.Helper()
	cfg := service_analytics.AnalyticsSettings{LostClientDays: days}
	require.NoError(e.t, cfg.Validate(e.db.AdminContext()))
	raw, err := json.Marshal(cfg)
	require.NoError(e.t, err)
	e.exec(`INSERT INTO sys_configuration_settings (key, data, version, updated_at)
		VALUES ('service_analytics', $1::jsonb, 1, NOW())
		ON CONFLICT (key) DO UPDATE SET data = EXCLUDED.data, version = sys_configuration_settings.version + 1, updated_at = NOW()`, string(raw))
}

func (e *a16Env) listTasks(f reminder_repo.TaskFilter) []reminder.Task {
	e.t.Helper()
	tasks, _, err := reminder_repo.ListTasks(e.sysCtx(), f)
	require.NoError(e.t, err)
	return tasks
}

func reportRows(t *testing.T, body fields) []fields {
	t.Helper()
	raw, ok := body["items"].([]any)
	require.True(t, ok, "expected items array in report response: %v", body)
	out := make([]fields, 0, len(raw))
	for _, r := range raw {
		out = append(out, r.(fields))
	}
	return out
}

// ============================================================================
// 1. Control example #1: Visit reminders, reschedule, 2 concurrent workers,
//    post-claim reschedule race, cancel/no-show/in_progress, multi-segment,
//    and live HTTP transactional hooks.
// ============================================================================
func TestA16VisitRemindersRescheduleAndConcurrency(t *testing.T) {
	e := openA16(t)
	e.setContact(e.organization, e.customer, "visit.client@example.test", "email", "granted")

	ruleID := e.saveRule(fields{
		"organizationId":  e.organization,
		"kind":            "visit",
		"name":            "Напоминание за 24 часа",
		"enabled":         true,
		"timeZone":        "Europe/Moscow",
		"leadHours":       24,
		"minLeadMinutes":  30,
		"channel":         "email",
		"deliveryMode":    "client_email",
		"emailAccountId":  e.emailAccID,
		"responsibleMode": "document_advisor",
		"subjectTemplate": "Напоминание о записи {{.EventDate}} {{.EventTime}}",
		"bodyTemplate":    "Ждём вас {{.EventDate}} {{.EventTime}} ({{.Vehicle}}).",
	})

	// Control example: Apr 15 10:00 MSK -> rescheduled to Apr 16 14:00 MSK.
	apr15 := time.Date(2026, 4, 15, 10, 0, 0, 0, e.msk)
	apr16 := time.Date(2026, 4, 16, 14, 0, 0, 0, e.msk)
	e.setClock(time.Date(2026, 4, 10, 10, 0, 0, 0, e.msk))

	bookingID := e.insertBooking(e.organization, e.customer, e.car, "RB-A16-01", apr15, apr15.Add(time.Hour), "confirmed", "")

	// Dry-run test_rule does not send any external email.
	preview := send(t, e.manager, 200, http.MethodPost, _a16RemindersPath+"test_rule/preview", fields{
		"ruleId":    ruleID,
		"bookingId": bookingID,
	})["data"].(fields)
	require.Equal(t, false, preview["externalSent"])
	require.Empty(t, e.smtp.mails())

	// Plan initial reminder for Apr 15 10:00 -> Apr 14 10:00 MSK.
	require.NoError(t, e.engine.SyncAppointment(e.sysCtx(), bookingID))
	tasksBefore := e.listTasks(reminder_repo.TaskFilter{BasisType: reminder.BasisBooking, BasisID: &bookingID})
	require.Len(t, tasksBefore, 1)
	require.Equal(t, reminder.StatusScheduled, tasksBefore[0].Status)
	require.True(t, tasksBefore[0].ScheduledFor.Equal(apr15.Add(-24*time.Hour).UTC()))

	// Reschedule appointment to Apr 16 14:00 MSK.
	e.setClock(time.Date(2026, 4, 11, 10, 0, 0, 0, e.msk))
	e.exec(`UPDATE doc_resource_bookings SET starts_at=$2, ends_at=$3, version=version+1 WHERE id=$1`, bookingID, apr16, apr16.Add(time.Hour))
	e.exec(`UPDATE doc_resource_bookings__allocations SET starts_at=$2, ends_at=$3 WHERE document_id=$1`, bookingID, apr16, apr16.Add(time.Hour))
	require.NoError(t, e.engine.SyncAppointment(e.sysCtx(), bookingID))

	tasksAfter := e.listTasks(reminder_repo.TaskFilter{BasisType: reminder.BasisBooking, BasisID: &bookingID})
	require.Len(t, tasksAfter, 2)
	statusCounts := map[reminder.TaskStatus]int{}
	for _, tk := range tasksAfter {
		statusCounts[tk.Status]++
	}
	require.Equal(t, 1, statusCounts[reminder.StatusSuperseded])
	require.Equal(t, 1, statusCounts[reminder.StatusScheduled])

	// At old reminder time (Apr 14 10:00 MSK): 0 emails sent!
	e.setClock(time.Date(2026, 4, 14, 10, 0, 0, 0, e.msk))
	processed, err := e.engine.ProcessDueBatch(e.sysCtx(), "worker-old", 10)
	require.NoError(t, err)
	require.Zero(t, processed)
	require.Empty(t, e.smtp.mails())

	// At new reminder time (Apr 15 14:00 MSK): 2 concurrent workers race -> strictly 1 email!
	e.setClock(time.Date(2026, 4, 15, 14, 0, 0, 0, e.msk))
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			_, errs[idx] = e.engine.ProcessDueBatch(e.sysCtx(), fmt.Sprintf("worker-%d", idx), 10)
		}(i)
	}
	wg.Wait()
	require.NoError(t, errs[0])
	require.NoError(t, errs[1])

	mails := e.smtp.mails()
	require.Len(t, mails, 1, "two concurrent workers must send strictly one email")
	require.Contains(t, mails[0].Rcpt, "visit.client@example.test")
	require.Contains(t, mails[0].Body, "16.04.2026 14:00")

	// Replay SyncAppointment + ProcessDueBatch -> still 1 email (no duplicate).
	require.NoError(t, e.engine.SyncAppointment(e.sysCtx(), bookingID))
	_, err = e.engine.ProcessDueBatch(e.sysCtx(), "worker-replay", 10)
	require.NoError(t, err)
	require.Len(t, e.smtp.mails(), 1)

	t.Run("post_claim_reschedule_cancels_before_smtp_send", func(t *testing.T) {
		e.smtp.reset()
		apr20 := time.Date(2026, 4, 20, 10, 0, 0, 0, e.msk)
		apr22 := time.Date(2026, 4, 22, 15, 0, 0, 0, e.msk)
		e.setClock(time.Date(2026, 4, 18, 10, 0, 0, 0, e.msk))
		b2 := e.insertBooking(e.organization, e.customer, e.car, "RB-A16-02", apr20, apr20.Add(time.Hour), "confirmed", "")
		require.NoError(t, e.engine.SyncAppointment(e.sysCtx(), b2))

		// Advance to due time and claim task (Phase 1a).
		e.setClock(time.Date(2026, 4, 19, 10, 5, 0, 0, e.msk))
		claimed, err := e.engine.ClaimNextDue(e.sysCtx(), "worker-claim")
		require.NoError(t, err)
		require.NotNil(t, claimed)
		require.Equal(t, b2, claimed.BasisID)

		// Concurrent reschedule updates booking start BEFORE ProcessClaimed runs Phase 1b!
		e.exec(`UPDATE doc_resource_bookings SET starts_at=$2, ends_at=$3, version=version+1 WHERE id=$1`, b2, apr22, apr22.Add(time.Hour))
		e.exec(`UPDATE doc_resource_bookings__allocations SET starts_at=$2, ends_at=$3 WHERE document_id=$1`, b2, apr22, apr22.Add(time.Hour))

		require.NoError(t, e.engine.ProcessClaimed(e.sysCtx(), claimed))
		require.Empty(t, e.smtp.mails(), "live Phase 1b re-check must abort send after concurrent reschedule")

		updated, err := reminder_repo.GetTask(e.sysCtx(), claimed.ID)
		require.NoError(t, err)
		require.Equal(t, reminder.StatusSuperseded, updated.Status)
	})

	t.Run("cancel_noshow_inprogress_and_multisegment_booking", func(t *testing.T) {
		e.smtp.reset()
		e.setClock(time.Date(2026, 4, 23, 10, 0, 0, 0, e.msk))
		apr26 := time.Date(2026, 4, 26, 10, 0, 0, 0, e.msk)

		for _, st := range []string{"cancelled", "no_show", "in_progress"} {
			bid := e.insertBooking(e.organization, e.customer, e.car, "RB-ST-"+st, apr26, apr26.Add(time.Hour), "confirmed", "")
			require.NoError(t, e.engine.SyncAppointment(e.sysCtx(), bid))
			e.exec(`UPDATE doc_resource_bookings SET status=$2 WHERE id=$1`, bid, st)
			require.NoError(t, e.engine.SyncAppointment(e.sysCtx(), bid))
			list := e.listTasks(reminder_repo.TaskFilter{BasisType: reminder.BasisBooking, BasisID: &bid})
			require.Len(t, list, 1)
			require.Equal(t, reminder.StatusCancelled, list[0].Status, "booking status %s must cancel task", st)
		}

		// Multi-segment booking (10:00 on post1 and 11:30 on post2) -> exactly 1 reminder anchored at MIN(starts_at)=10:00.
		multiID := e.insertBooking(e.organization, e.customer, e.car, "RB-MULTI", apr26, apr26.Add(2*time.Hour), "confirmed", "")
		e.exec(`INSERT INTO doc_resource_bookings__allocations (line_id, document_id, line_no, resource_id, starts_at, ends_at)
			VALUES ($1, $2, 2, $3, $4, $5)`,
			id.New(), multiID, e.post2, apr26.Add(90*time.Minute), apr26.Add(150*time.Minute))
		require.NoError(t, e.engine.SyncAppointment(e.sysCtx(), multiID))
		multiTasks := e.listTasks(reminder_repo.TaskFilter{BasisType: reminder.BasisBooking, BasisID: &multiID})
		require.Len(t, multiTasks, 1)
		require.True(t, multiTasks[0].ScheduledFor.Equal(apr26.Add(-24*time.Hour).UTC()))
	})

	t.Run("live_http_book_and_reschedule_transactional_hooks", func(t *testing.T) {
		futureDay := time.Now().In(e.msk).AddDate(0, 0, 10)
		start1 := time.Date(futureDay.Year(), futureDay.Month(), futureDay.Day(), 10, 0, 0, 0, e.msk)
		start2 := start1.AddDate(0, 0, 1).Add(4 * time.Hour)

		booked := send(t, e.manager, 200, http.MethodPost, _appointments+"book/run", fields{
			"resources":      []fields{{"resourceId": e.post1}},
			"startsAt":       start1.UTC().Format(time.RFC3339),
			"endsAt":         start1.Add(time.Hour).UTC().Format(time.RFC3339),
			"timeZone":       "Europe/Moscow",
			"organizationId": e.organization,
			"customerId":     e.customer,
			"vehicleId":      e.car,
			"phone":          "+7 900 812-01-23",
			"model":          "VW Golf VII",
		})["result"].(fields)["data"].(fields)
		bidStr := booked["bookingId"].(string)

		// Immediately visible in service_reminders without manual sync!
		q1 := send(t, e.manager, 200, http.MethodPost, _a16RemindersPath+"tasks/preview", fields{"bookingId": bidStr})["data"].(fields)["rows"].([]any)
		require.Len(t, q1, 1)
		require.Equal(t, "scheduled", q1[0].(fields)["status"])

		// Reschedule via HTTP -> old task superseded, new task scheduled!
		send(t, e.manager, 200, http.MethodPost, _appointments+"reschedule/run", fields{
			"bookingId": bidStr,
			"version":   booked["version"],
			"startsAt":  start2.UTC().Format(time.RFC3339),
			"endsAt":    start2.Add(time.Hour).UTC().Format(time.RFC3339),
		})
		q2 := send(t, e.manager, 200, http.MethodPost, _a16RemindersPath+"tasks/preview", fields{"bookingId": bidStr})["data"].(fields)["rows"].([]any)
		require.Len(t, q2, 2)
		statuses := map[string]int{}
		for _, r := range q2 {
			statuses[r.(fields)["status"].(string)]++
		}
		require.Equal(t, 1, statuses["superseded"])
		require.Equal(t, 1, statuses["scheduled"])
	})
}

// ============================================================================
// 2. Control example #2: Consents, revocation between plan & send, email edit
//    reset, multi-org consents, ownership transfer, disabled transport, no PII.
// ============================================================================
func TestA16ConsentsPrivacyAndOwnershipTransfer(t *testing.T) {
	e := openA16(t)
	e.setClock(time.Date(2026, 4, 10, 10, 0, 0, 0, e.msk))

	// Organization 2 to test per-organization consent separation.
	org2 := id.New()
	e.exec(`INSERT INTO cat_organizations (id, code, name, is_default) VALUES ($1, 'ORG-2', 'ООО СТО Филиал 2', FALSE)`, org2)

	for _, orgID := range []id.ID{e.organization, org2} {
		e.saveRule(fields{
			"organizationId":  orgID,
			"kind":            "visit",
			"name":            "Визит " + orgID.String()[:6],
			"enabled":         true,
			"timeZone":        "Europe/Moscow",
			"leadHours":       24,
			"channel":         "email",
			"deliveryMode":    "client_email",
			"emailAccountId":  e.emailAccID,
			"responsibleMode": "organization_managers",
		})
	}

	// 2a. Preferred channel email WITHOUT consent -> blocked_consent, 0 emails.
	e.setContact(e.organization, e.customer, "noconsent@example.test", "email", "")
	apr15 := time.Date(2026, 4, 15, 10, 0, 0, 0, e.msk)
	b1 := e.insertBooking(e.organization, e.customer, e.car, "RB-CONS-1", apr15, apr15.Add(time.Hour), "confirmed", "")
	require.NoError(t, e.engine.SyncAppointment(e.sysCtx(), b1))
	t1 := e.listTasks(reminder_repo.TaskFilter{BasisType: reminder.BasisBooking, BasisID: &b1})
	require.Len(t, t1, 1)
	require.Equal(t, reminder.StatusBlockedConsent, t1[0].Status)
	e.setClock(apr15.Add(-23 * time.Hour))
	_, err := e.engine.ProcessDueBatch(e.sysCtx(), "w-cons", 10)
	require.NoError(t, err)
	require.Empty(t, e.smtp.mails())

	// 2b. Grant consent -> schedule -> REVOKE before send -> Phase 1b blocks, 0 emails!
	e.setClock(time.Date(2026, 4, 10, 10, 0, 0, 0, e.msk))
	e.setContact(e.organization, e.customer, "revoked.secret@example.test", "email", "granted")
	apr16 := time.Date(2026, 4, 16, 10, 0, 0, 0, e.msk)
	b2 := e.insertBooking(e.organization, e.customer, e.car, "RB-CONS-2", apr16, apr16.Add(time.Hour), "confirmed", "")
	require.NoError(t, e.engine.SyncAppointment(e.sysCtx(), b2))
	t2Before := e.listTasks(reminder_repo.TaskFilter{BasisType: reminder.BasisBooking, BasisID: &b2})
	require.Len(t, t2Before, 1)
	require.Equal(t, reminder.StatusScheduled, t2Before[0].Status)

	// Revoke consent BEFORE worker dispatches (without touching the task first).
	e.setContact(e.organization, e.customer, "revoked.secret@example.test", "email", "revoked")
	e.setClock(apr16.Add(-23 * time.Hour))
	_, err = e.engine.ProcessDueBatch(e.sysCtx(), "w-revoke", 10)
	require.NoError(t, err)
	require.Empty(t, e.smtp.mails(), "revoked consent must block send right before SMTP")

	t2After, err := reminder_repo.GetTask(e.sysCtx(), t2Before[0].ID)
	require.NoError(t, err)
	require.Equal(t, reminder.StatusBlockedConsent, t2After.Status)
	require.NotContains(t, t2After.ReasonMessage, "revoked.secret@example.test", "PII must never leak into reason_message")

	// 2c. Edit email address resets consent -> 0 emails!
	e.setClock(time.Date(2026, 4, 10, 10, 0, 0, 0, e.msk))
	e.setContact(e.organization, e.customer, "old.addr@example.test", "email", "granted")
	apr17 := time.Date(2026, 4, 17, 10, 0, 0, 0, e.msk)
	b3 := e.insertBooking(e.organization, e.customer, e.car, "RB-CONS-3", apr17, apr17.Add(time.Hour), "confirmed", "")
	require.NoError(t, e.engine.SyncAppointment(e.sysCtx(), b3))

	// Change email address (customer_events resets consent on address change).
	e.setContact(e.organization, e.customer, "new.unverified@example.test", "", "")
	e.setClock(apr17.Add(-23 * time.Hour))
	_, err = e.engine.ProcessDueBatch(e.sysCtx(), "w-edit", 10)
	require.NoError(t, err)
	require.Empty(t, e.smtp.mails(), "edited email resets consent and must not send")

	// 2d. Multi-organization: granted in Org1, denied in Org2.
	e.setClock(time.Date(2026, 4, 10, 10, 0, 0, 0, e.msk))
	e.setContact(e.organization, e.customer, "multi.org@example.test", "email", "granted")
	e.setContact(org2, e.customer, "multi.org@example.test", "email", "denied")
	apr18 := time.Date(2026, 4, 18, 10, 0, 0, 0, e.msk)
	bOrg1 := e.insertBooking(e.organization, e.customer, e.car, "RB-ORG1", apr18, apr18.Add(time.Hour), "confirmed", "")
	bOrg2 := e.insertBooking(org2, e.customer, e.car, "RB-ORG2", apr18, apr18.Add(time.Hour), "confirmed", "")
	require.NoError(t, e.engine.SyncAppointment(e.sysCtx(), bOrg1))
	require.NoError(t, e.engine.SyncAppointment(e.sysCtx(), bOrg2))

	e.setClock(apr18.Add(-23 * time.Hour))
	_, err = e.engine.ProcessDueBatch(e.sysCtx(), "w-multiorg", 10)
	require.NoError(t, err)
	require.Len(t, e.smtp.mails(), 1, "only Org1 with granted consent must send")

	// 2e. Ownership transfer cancels Owner A's pending tasks and never leaks Owner A's contact.
	e.smtp.reset()
	e.setClock(time.Date(2026, 4, 10, 10, 0, 0, 0, e.msk))
	e.exec(`UPDATE doc_resource_bookings SET status = 'completed' WHERE status = 'confirmed'`)
	e.saveRule(fields{
		"organizationId":  e.organization,
		"kind":            "next_service",
		"name":            "ТО авто",
		"enabled":         true,
		"timeZone":        "Europe/Moscow",
		"leadDays":        14,
		"leadMileageKm":   1000,
		"triggerMode":     "either",
		"sendHour":        10,
		"channel":         "email",
		"deliveryMode":    "client_email",
		"emailAccountId":  e.emailAccID,
		"responsibleMode": "organization_managers",
	})
	e.exec(`UPDATE cat_vehicles SET next_service_date = '2026-04-20' WHERE id = $1`, e.car)
	require.NoError(t, e.engine.SyncVehicle(e.sysCtx(), e.car, false, nil))
	vehTasksBefore := e.listTasks(reminder_repo.TaskFilter{BasisType: reminder.BasisVehicle, BasisID: &e.car})
	require.Len(t, vehTasksBefore, 1)
	require.Equal(t, reminder.StatusScheduled, vehTasksBefore[0].Status)

	ownerB := id.New()
	e.exec(`INSERT INTO cat_counterparties (id, code, name, email) VALUES ($1, 'CU-OWNER-B', 'Новый Владелец', 'ownerb@example.test')`, ownerB)
	e.exec(`UPDATE cat_vehicles SET proprietor_id = $2 WHERE id = $1`, e.car, ownerB)
	require.NoError(t, e.engine.SyncVehicle(e.sysCtx(), e.car, true, &ownerB))

	vehTasksAfter := e.listTasks(reminder_repo.TaskFilter{BasisType: reminder.BasisVehicle, BasisID: &e.car})
	var oldCancelled, newBlocked bool
	for _, tk := range vehTasksAfter {
		if tk.ID == vehTasksBefore[0].ID && tk.Status == reminder.StatusCancelled {
			oldCancelled = true
		}
		if tk.CustomerID != nil && *tk.CustomerID == ownerB && (tk.Status == reminder.StatusBlockedConsent || tk.Status == reminder.StatusBlockedNoChannel) {
			newBlocked = true
		}
	}
	require.True(t, oldCancelled, "Owner A's pending ТО task must be cancelled on ownership transfer")
	require.True(t, newBlocked, "Owner B without contact/consent must be blocked, never inheriting Owner A's consent")

	// 2f. Disabled email account -> blocked_transport, 0 emails.
	e.smtp.reset()
	e.setClock(time.Date(2026, 4, 10, 10, 0, 0, 0, e.msk))
	apr25 := time.Date(2026, 4, 25, 10, 0, 0, 0, e.msk)
	bDis := e.insertBooking(e.organization, e.customer, e.car, "RB-DIS-ACC", apr25, apr25.Add(time.Hour), "confirmed", "")
	require.NoError(t, e.engine.SyncAppointment(e.sysCtx(), bDis))
	e.exec(`UPDATE sys_automation_accounts SET is_active = FALSE WHERE id = $1`, e.emailAccID)
	e.setClock(apr25.Add(-23 * time.Hour))
	_, err = e.engine.ProcessDueBatch(e.sysCtx(), "w-dis", 10)
	require.NoError(t, err)
	require.Empty(t, e.smtp.mails())
	tDis := e.listTasks(reminder_repo.TaskFilter{BasisType: reminder.BasisBooking, BasisID: &bDis})
	require.Equal(t, reminder.StatusBlockedTransport, tDis[0].Status)
}

// ============================================================================
// 3. Control examples #3 & #4: Next Service (ТО) & Deferred Work reminders.
// ============================================================================
func TestA16NextServiceAndDeferredWorkReminders(t *testing.T) {
	e := openA16(t)
	e.setContact(e.organization, e.customer, "to.client@example.test", "email", "granted")
	e.setClock(time.Date(2026, 5, 1, 10, 0, 0, 0, e.msk))

	e.saveRule(fields{
		"organizationId":  e.organization,
		"kind":            "next_service",
		"name":            "ТО за 14 дней или 1000 км",
		"enabled":         true,
		"timeZone":        "Europe/Moscow",
		"leadDays":        14,
		"leadMileageKm":   1000,
		"triggerMode":     "either",
		"sendHour":        10,
		"channel":         "email",
		"deliveryMode":    "client_email",
		"emailAccountId":  e.emailAccID,
		"responsibleMode": "organization_managers",
	})

	// 3a. Unknown mileage (0 in cat_vehicles, no reg_vehicle_history) must NOT fire mileage trigger.
	carUnknown := id.New()
	e.exec(`INSERT INTO cat_vehicles(id,code,name,proprietor_id,mileage,next_service_mileage,vin,plate) VALUES($1,'V-UNK','Mazda 3',$2,0,60000,'JMZ00000000000001','В001ВВ77')`, carUnknown, e.customer)
	require.NoError(t, e.engine.SyncVehicle(e.sysCtx(), carUnknown, false, nil))
	unkTasks := e.listTasks(reminder_repo.TaskFilter{BasisType: reminder.BasisVehicle, BasisID: &carUnknown})
	require.Empty(t, unkTasks, "unknown mileage must never be equated to 0 km")

	// 3b. Mileage from reg_vehicle_history stored as types.Quantity (59200 * 10000) triggers mileage threshold (60000 - 1000 = 59000).
	// Also set next_service_date = 2026-05-10 (within 14 days) -> both conditions met simultaneously -> strictly ONE deduplicated task with date_and_mileage!
	e.exec(`UPDATE cat_vehicles SET next_service_date = '2026-05-10', next_service_mileage = 60000, mileage = 50000 WHERE id = $1`, e.car)
	e.exec(`INSERT INTO reg_vehicle_history (period, vehicle_id, plate, mileage, proprietor_id)
		VALUES ('2026-04-30T10:00:00Z', $1, 'А101АА77', 592000000, $2)`, e.car, e.customer)
	require.NoError(t, e.engine.SyncVehicle(e.sysCtx(), e.car, false, nil))
	toTasks := e.listTasks(reminder_repo.TaskFilter{BasisType: reminder.BasisVehicle, BasisID: &e.car})
	require.Len(t, toTasks, 1, "simultaneous date and mileage triggers must produce a single reminder")
	require.Equal(t, "date_and_mileage", toTasks[0].TriggerReason)

	// 3c. Arbitrary non-ТО closed work order (RK-1 Express) MUST NOT close the ТО cycle!
	woOther := e.insertWorkOrder(e.organization, e.customer, e.car, "ZN-NON-TO", time.Date(2026, 5, 1, 12, 0, 0, 0, e.msk), _a16StateClosed, _a16RepairKindExpress, true, nil)
	isTO, err := reminder_repo.IsWorkOrderScheduledMaintenance(e.sysCtx(), woOther)
	require.NoError(t, err)
	require.False(t, isTO, "arbitrary repair kind RK-1 must not be treated as scheduled maintenance ТО")

	// 3d. Confirmed ТО work order (RK-3 «Техническое обслуживание») closes ТО cycle & stops active ТО reminder!
	woTO := e.insertWorkOrder(e.organization, e.customer, e.car, "ZN-TO-60", time.Date(2026, 5, 2, 12, 0, 0, 0, e.msk), _a16StateClosed, _a16RepairKindTO, true, nil)
	isTO, err = reminder_repo.IsWorkOrderScheduledMaintenance(e.sysCtx(), woTO)
	require.NoError(t, err)
	require.True(t, isTO)
	closedDate := types.NewDate(2026, 5, 10)
	require.NoError(t, reminder_repo.RecordServiceCycleCompletion(e.sysCtx(), e.car, &woTO, e.clock, 59500, &closedDate, 60000, "ТО выполнено", nil))
	require.NoError(t, e.engine.SyncVehicle(e.sysCtx(), e.car, false, nil))
	toAfterClose, err := reminder_repo.GetTask(e.sysCtx(), toTasks[0].ID)
	require.NoError(t, err)
	require.Equal(t, reminder.StatusCancelled, toAfterClose.Status)

	// 3e. Calling complete_service command with new nextServiceDate starts a brand new cycle!
	send(t, e.manager, 200, http.MethodPost, _a16RemindersPath+"complete_service/run", fields{
		"vehicleId":          e.car,
		"completedMileageKm": 60000,
		"nextServiceDate":    "2026-05-25",
		"nextServiceMileage": 75000,
		"nextServiceNote":    "ТО-75",
	})
	e.setClock(time.Date(2026, 5, 12, 10, 0, 0, 0, e.msk))
	require.NoError(t, e.engine.SyncVehicle(e.sysCtx(), e.car, false, nil))
	toNewCycle := e.listTasks(reminder_repo.TaskFilter{BasisType: reminder.BasisVehicle, BasisID: &e.car, Status: reminder.StatusScheduled})
	require.Len(t, toNewCycle, 1)
	require.NotEqual(t, toTasks[0].CycleKey, toNewCycle[0].CycleKey)

	// 4. Deferred work reminders: partial execution (qty 2, done 1 -> still reminds), explicit remindOn, decline -> stop, restore -> resume!
	e.saveRule(fields{
		"organizationId":     e.organization,
		"kind":               "deferred_work",
		"name":               "Отложенные работы",
		"enabled":            true,
		"timeZone":           "Europe/Moscow",
		"deferIntervalDays":  7,
		"urgentIntervalDays": 2,
		"sendHour":           10,
		"channel":            "email",
		"deliveryMode":       "client_email",
		"emailAccountId":     e.emailAccID,
		"responsibleMode":    "organization_managers",
	})

	// Create repair request with deferred brakes work (qty=2).
	reqResp := send(t, e.manager, 201, http.MethodPost, "/document/repair-request", fields{
		"number":         "ZR-DEF-01",
		"date":           "2026-05-01T10:00:00Z",
		"organizationId": e.organization,
		"clientName":     "Клиент Тестов",
		"vehicleId":      e.car,
		"advisorId":      e.advisor,
		"currencyId":     e.currency,
		"phone":          "+79008120123",
		"model":          "VW Golf VII",
		"reasons":        []fields{{"reasonCode": 1, "complaint": "Скрип тормозов"}},
		"lines": []fields{
			{"reasonCode": 1, "itemId": e.brakesItem, "quantity": 2, "price": "3000", "decision": "deferred"},
		},
	})
	require.NotEmpty(t, reqResp["id"])

	recs := send(t, e.manager, 200, http.MethodPost, _a16RecsPath+"list/preview", fields{"vehicleId": e.car, "state": "actual"})["data"].(fields)["rows"].([]any)
	require.Len(t, recs, 1)
	recIDStr := recs[0].(fields)["id"].(string)
	recID, err := id.Parse(recIDStr)
	require.NoError(t, err)

	// Explicit follow-up date overrides interval.
	send(t, e.manager, 200, http.MethodPost, _a16RemindersPath+"set_recommendation_remind/run", fields{
		"recommendationId": recIDStr,
		"remindOn":         "2026-05-15",
		"note":             "После праздников",
	})
	e.setClock(time.Date(2026, 5, 10, 10, 0, 0, 0, e.msk))
	require.NoError(t, e.engine.SyncRecommendation(e.sysCtx(), recID))

	recTasks := e.listTasks(reminder_repo.TaskFilter{BasisType: reminder.BasisRecommendation, BasisID: &recID, Status: reminder.StatusScheduled})
	require.Len(t, recTasks, 1)
	require.Equal(t, reminder.StatusScheduled, recTasks[0].Status)
	require.Equal(t, "remind_date", recTasks[0].TriggerReason)
	require.Equal(t, 15, recTasks[0].ScheduledFor.In(e.msk).Day())

	// Partial completion (1 of 2 done): recommendation stays actual -> reminder remains active!
	e.exec(`UPDATE reg_car_recommendations SET done_quantity = 10000 WHERE recommendation = $1`, recID.String())
	require.NoError(t, e.engine.SyncRecommendation(e.sysCtx(), recID))
	stillActive := e.listTasks(reminder_repo.TaskFilter{BasisType: reminder.BasisRecommendation, BasisID: &recID, Status: reminder.StatusScheduled})
	require.Len(t, stillActive, 1, "partially completed recommendation (1 of 2 done) must continue reminding")

	// Decline recommendation -> stops reminding!
	var refusalID string
	require.NoError(t, e.db.Pool.QueryRow(e.db.AdminContext(), `SELECT id::text FROM cat_refusal_reasons WHERE name='Дорого'`).Scan(&refusalID))
	send(t, e.manager, 200, http.MethodPost, _a16RecsPath+"decline/run", fields{
		"recommendationId": recIDStr,
		"refusalReasonId":  refusalID,
		"comment":          "Клиент отказался",
	})
	require.NoError(t, e.engine.SyncRecommendation(e.sysCtx(), recID))
	afterDecline := e.listTasks(reminder_repo.TaskFilter{BasisType: reminder.BasisRecommendation, BasisID: &recID, Status: reminder.StatusScheduled})
	require.Empty(t, afterDecline, "declined recommendation must stop reminding")

	// Restore recommendation -> resumes reminding!
	send(t, e.manager, 200, http.MethodPost, _a16RecsPath+"restore/run", fields{"recommendationId": recIDStr})
	require.NoError(t, e.engine.SyncRecommendation(e.sysCtx(), recID))
	afterRestore := e.listTasks(reminder_repo.TaskFilter{BasisType: reminder.BasisRecommendation, BasisID: &recID, Status: reminder.StatusScheduled})
	require.Len(t, afterRestore, 1, "restored recommendation must resume reminding")
}

// ============================================================================
// 4. Control examples #5, #6, #7, #8: All 5 СКД Analytics Reports + Drill-down,
//    Threshold Configuration, Inclusive Boundary, CEL Privacy, Rename Stability.
// ============================================================================
func TestA16AnalyticsConversionRepeatLostRefusalsAndDurations(t *testing.T) {
	e := openA16(t)

	// ----- Control example #5: Conversion funnel (10 -> 6 -> 4 -> 3 -> 2) -----
	baseDay := time.Date(2026, 3, 10, 10, 0, 0, 0, time.UTC)
	for i := 1; i <= 10; i++ {
		evID := id.New()
		evState := "open"
		refusal := ""
		result := ""
		if i == 8 || i == 9 {
			evState = "refused"
			refusal = "Высокая цена"
		} else if i == 10 {
			evState = "cancelled"
			result = "Отменил сам"
		}
		var rrID *id.ID
		if i <= 6 {
			r := id.New()
			rrID = &r
			e.exec(`INSERT INTO doc_repair_requests
				(id, number, date, organization_id, client_name, phone, model, vehicle_id, advisor_id, currency_id, vat_mode, total_amount, agreed_amount, posted, deletion_mark, version, created_at, updated_at)
				VALUES ($1, $2, $3, $4, 'Клиент Тестов', '+79008120123', 'Golf', $5, $6, $7, 'none', 0, 0, TRUE, FALSE, 1, $3, $3)`,
				r, fmt.Sprintf("ZR-FUN-%02d", i), baseDay.Add(time.Duration(i)*time.Hour), e.organization, e.car, e.advisor, e.currency)
		}
		var woID *id.ID
		if i <= 3 {
			st := _a16StateWorking
			if i <= 2 {
				st = _a16StateClosed
			}
			w := e.insertWorkOrder(e.organization, e.customer, e.car, fmt.Sprintf("ZN-FUN-%02d", i), baseDay.Add(time.Duration(i)*time.Hour+30*time.Minute), st, _a16RepairKindExpress, true, rrID)
			woID = &w
		}
		if i <= 4 {
			rbID := e.insertBooking(e.organization, e.customer, e.car, fmt.Sprintf("RB-FUN-%02d", i), baseDay.Add(time.Duration(i)*time.Hour+15*time.Minute), baseDay.Add(time.Duration(i)*time.Hour+75*time.Minute), "confirmed", "")
			if rrID != nil {
				e.exec(`UPDATE doc_resource_bookings__automotive SET repair_request_type='RepairRequest', repair_request_id=$2 WHERE id=$1`, rbID, *rrID)
			}
			if woID != nil {
				e.exec(`UPDATE doc_resource_bookings SET work_order_id=$2, status='completed' WHERE id=$1`, rbID, *woID)
			}
		}
		e.exec(`INSERT INTO sys_customer_events
			(id, organization_id, created_at, channel, caller, phone, email, subject, customer_id, employee_id, goal, state, result, refusal, version)
			VALUES ($1, $2, $3, 'phone', 'Клиент Тестов', '+79008120123', '', $4, $5, $6, '', $7, $8, $9, 1)`,
			evID, e.organization, baseDay.Add(time.Duration(i)*time.Minute), fmt.Sprintf("Обращение #%d", i), e.customer, e.advisor, evState, result, refusal)
		if rrID != nil {
			e.exec(`INSERT INTO automotive_event_requests (repair_request_id, event_id) VALUES ($1, $2)`, *rrID, evID)
		}
	}
	// Direct walk-in work order must NOT distort from_interaction cohort!
	_ = e.insertWorkOrder(e.organization, e.customer, e.car, "ZN-WALKIN-1", baseDay.Add(24*time.Hour), _a16StateClosed, _a16RepairKindExpress, true, nil)

	convQuery := fields{
		"select":  []string{"organization_id", "entry_type", "denominator", "requests_count", "requests_pct", "appointments_count", "appointments_pct", "visits_count", "visits_pct", "completed_count", "completed_pct", "refused_count", "cancelled_count"},
		"filters": fields{"from_date": "2026-03-01", "to_date": "2026-03-31"},
	}
	convResp := send(t, e.manager, 200, http.MethodPost, "/reports/"+content.ConversionReport, convQuery)
	convRows := reportRows(t, convResp)
	var cohort, walkIn fields
	for _, r := range convRows {
		if r["entry_type"] == "from_interaction" {
			cohort = r
		} else if r["entry_type"] == "direct_walk_in" {
			walkIn = r
		}
	}
	require.NotNil(t, cohort, "from_interaction cohort row missing: %v", convRows)
	require.EqualValues(t, 10, cohort["denominator"])
	require.EqualValues(t, 6, cohort["requests_count"])
	require.Equal(t, "60", fmt.Sprint(cohort["requests_pct"]))
	require.EqualValues(t, 4, cohort["appointments_count"])
	require.Equal(t, "40", fmt.Sprint(cohort["appointments_pct"]))
	require.EqualValues(t, 3, cohort["visits_count"])
	require.Equal(t, "30", fmt.Sprint(cohort["visits_pct"]))
	require.EqualValues(t, 2, cohort["completed_count"])
	require.Equal(t, "20", fmt.Sprint(cohort["completed_pct"]))
	require.EqualValues(t, 2, cohort["refused_count"])
	require.EqualValues(t, 1, cohort["cancelled_count"])

	require.NotNil(t, walkIn, "direct_walk_in must be reported separately from interaction cohort")
	require.EqualValues(t, 1, walkIn["denominator"])
	require.EqualValues(t, 1, walkIn["completed_count"])

	// Empty period returns 0 rows cleanly (no division by zero error).
	emptyConv := send(t, e.manager, 200, http.MethodPost, "/reports/"+content.ConversionReport, fields{
		"select":  []string{"entry_type", "denominator", "requests_pct"},
		"filters": fields{"from_date": "2025-01-01", "to_date": "2025-01-31"},
	})
	require.Empty(t, reportRows(t, emptyConv))

	// Conversion drill-down returns underlying chains.
	convDrill := send(t, e.manager, 200, http.MethodPost, "/reports/"+content.ConversionReport+"/drilldown", fields{
		"query":  convQuery,
		"column": "completed_count",
		"row":    fields{"organization_id": e.organization.String(), "entry_type": "from_interaction"},
	})
	require.Equal(t, "2", fmt.Sprint(convDrill["total"]))
	require.Len(t, reportRows(t, convDrill), 2)

	// ----- Control example #6: Repeat & Lost clients (89/90/91 days, 2 cars, settings 90->120, CEL privacy) -----
	// Cutoff: 2026-06-30.
	mkClient := func(code, name string) (id.ID, id.ID) {
		cid, vid := id.New(), id.New()
		e.exec(`INSERT INTO cat_counterparties (id, code, name) VALUES ($1, $2, $3)`, cid, code, name)
		e.exec(`INSERT INTO cat_vehicles (id, code, name, proprietor_id) VALUES ($1, $2, $3, $4)`, vid, "V-"+code, "Авто "+name, cid)
		return cid, vid
	}
	cA, vA := mkClient("CL-89", "Клиент 89 дней")
	cB, vB := mkClient("CL-90", "Клиент 90 дней")
	cC, vC := mkClient("CL-91", "Клиент 91 день")
	_, _ = mkClient("CL-0", "Клиент без визитов")
	cE, vE1 := mkClient("CL-2CAR", "Клиент 2 авто")
	vE2 := id.New()
	e.exec(`INSERT INTO cat_vehicles (id, code, name, proprietor_id) VALUES ($1, 'V-2CAR-2', 'Второе авто', $2)`, vE2, cE)
	cF, vF := mkClient("CL-AFTER", "Клиент вернулся позже")

	e.insertWorkOrder(e.organization, cA, vA, "ZN-89", time.Date(2026, 4, 2, 10, 0, 0, 0, time.UTC), _a16StateClosed, _a16RepairKindExpress, true, nil)  // 89d before 2026-06-30
	e.insertWorkOrder(e.organization, cB, vB, "ZN-90-1", time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC), _a16StateClosed, _a16RepairKindExpress, true, nil) // prior visit
	woB2 := e.insertWorkOrder(e.organization, cB, vB, "ZN-90-2", time.Date(2026, 4, 1, 10, 0, 0, 0, time.UTC), _a16StateClosed, _a16RepairKindExpress, true, nil) // 90d before 2026-06-30
	e.insertWorkOrder(e.organization, cC, vC, "ZN-91", time.Date(2026, 3, 31, 10, 0, 0, 0, time.UTC), _a16StateClosed, _a16RepairKindExpress, true, nil)  // 91d before 2026-06-30
	e.insertWorkOrder(e.organization, cE, vE1, "ZN-E1", time.Date(2026, 1, 31, 10, 0, 0, 0, time.UTC), _a16StateClosed, _a16RepairKindExpress, true, nil) // 150d
	woE2 := e.insertWorkOrder(e.organization, cE, vE2, "ZN-E2", time.Date(2026, 6, 20, 10, 0, 0, 0, time.UTC), _a16StateClosed, _a16RepairKindExpress, true, nil) // 10d
	e.insertWorkOrder(e.organization, cF, vF, "ZN-F1", time.Date(2026, 3, 22, 10, 0, 0, 0, time.UTC), _a16StateClosed, _a16RepairKindExpress, true, nil)  // 100d
	e.insertWorkOrder(e.organization, cF, vF, "ZN-F2", time.Date(2026, 7, 5, 10, 0, 0, 0, time.UTC), _a16StateClosed, _a16RepairKindExpress, true, nil)   // after cutoff!

	// Repeat clients report checks Client B has 2 visits, Client E has 2 visits across 2 cars.
	repResp := send(t, e.manager, 200, http.MethodPost, "/reports/"+content.RepeatClientsReport, fields{
		"select":  []string{"customer_id", "total_visits", "is_repeat", "vehicles_count"},
		"filters": fields{"from_date": "2026-01-01", "to_date": "2026-06-30", "only_repeat": true},
	})
	repByClient := map[string]fields{}
	for _, r := range reportRows(t, repResp) {
		repByClient[fmt.Sprint(r["customer_id"])] = r
	}
	require.Contains(t, repByClient, cB.String())
	require.EqualValues(t, 2, repByClient[cB.String()]["total_visits"])
	require.Contains(t, repByClient, cE.String())
	require.EqualValues(t, 2, repByClient[cE.String()]["vehicles_count"])

	// Lost clients at default threshold 90 on 2026-06-30: B(90), C(91), F(100) are lost; A(89), D(0 visits), E(10) are NOT!
	lostQuery := fields{
		"select":  []string{"organization_id", "customer_id", "days_absent", "threshold_days", "is_lost", "last_work_order_id"},
		"filters": fields{"as_of_date": "2026-06-30"},
	}
	lostResp := send(t, e.manager, 200, http.MethodPost, "/reports/"+content.LostClientsReport, lostQuery)
	lostIDs := map[string]fields{}
	for _, r := range reportRows(t, lostResp) {
		lostIDs[fmt.Sprint(r["customer_id"])] = r
	}
	require.NotContains(t, lostIDs, cA.String(), "89 days must NOT be lost at threshold 90")
	require.Contains(t, lostIDs, cB.String(), "90 days MUST be lost at threshold 90 (inclusive)")
	require.EqualValues(t, 90, lostIDs[cB.String()]["days_absent"])
	require.Equal(t, woB2.String(), fmt.Sprint(lostIDs[cB.String()]["last_work_order_id"]))
	require.Contains(t, lostIDs, cC.String(), "91 days MUST be lost at threshold 90")
	require.NotContains(t, lostIDs, cE.String(), "client with recent visit on second vehicle must NOT be lost")
	require.Contains(t, lostIDs, cF.String(), "future visit after cutoff must NOT hide historical lost status on 2026-06-30")

	// Drill-down on lost client B lists factual visits ordered newest first, starting with last visit ZN-90-2,
	// and reports total="90" matching the clicked days_absent cell (no false "movements changed" warning).
	lostDrill := send(t, e.manager, 200, http.MethodPost, "/reports/"+content.LostClientsReport+"/drilldown", fields{
		"query":  lostQuery,
		"column": "days_absent",
		"row":    fields{"organization_id": e.organization.String(), "customer_id": cB.String()},
	})
	require.Equal(t, "90", fmt.Sprint(lostDrill["total"]))
	lostDrillRows := reportRows(t, lostDrill)
	require.Len(t, lostDrillRows, 2)
	require.Equal(t, woB2.String(), fmt.Sprint(lostDrillRows[0]["work_order_id"]))
	require.Equal(t, "ZN-90-2", fmt.Sprint(lostDrillRows[0]["work_order_id__number"]))

	// Cutoff 2026-07-10: Client F returned on 2026-07-05 -> no longer lost!
	lostJuly := send(t, e.manager, 200, http.MethodPost, "/reports/"+content.LostClientsReport, fields{
		"select":  []string{"customer_id", "days_absent"},
		"filters": fields{"as_of_date": "2026-07-10"},
	})
	for _, r := range reportRows(t, lostJuly) {
		require.NotEqual(t, cF.String(), fmt.Sprint(r["customer_id"]))
	}

	// Restricted user with CEL hiding woE2 must NOT falsely see Client E as lost and must NOT see woE2!
	restrictedMgr := e.asRole(registry.RoleManager, nil, []security.PolicyRule{&security_profile.PolicyRule{
		ID:         id.New(),
		Name:       "hide-e2",
		EntityName: "work_order",
		Actions:    []string{"read"},
		Expression: fmt.Sprintf("doc.id == %q", woE2.String()),
		Effect:     "deny",
		Enabled:    true,
	}})
	lostRestricted := send(t, restrictedMgr, 200, http.MethodPost, "/reports/"+content.LostClientsReport, lostQuery)
	for _, r := range reportRows(t, lostRestricted) {
		require.NotEqual(t, cE.String(), fmt.Sprint(r["customer_id"]), "hidden recent visit must prevent false lost classification")
		require.NotEqual(t, woE2.String(), fmt.Sprint(r["last_work_order_id"]), "hidden work order must never leak")
	}

	// Change threshold from 90 to 120 in configuration settings (no code change) -> B(90), C(91), F(100) are no longer lost!
	require.Error(t, (service_analytics.AnalyticsSettings{LostClientDays: 0}).Validate(e.db.AdminContext()))
	require.Error(t, (service_analytics.AnalyticsSettings{LostClientDays: 4000}).Validate(e.db.AdminContext()))
	e.setLostClientDays(120)

	lost120 := send(t, e.manager, 200, http.MethodPost, "/reports/"+content.LostClientsReport, lostQuery)
	lost120IDs := map[string]bool{}
	for _, r := range reportRows(t, lost120) {
		lost120IDs[fmt.Sprint(r["customer_id"])] = true
	}
	require.False(t, lost120IDs[cB.String()], "90 days < 120 threshold")
	require.False(t, lost120IDs[cC.String()], "91 days < 120 threshold")
	require.False(t, lost120IDs[cF.String()], "100 days < 120 threshold")

	// ----- Control example #7: Refusal reasons (separated kinds, no double-count, no deferred) -----
	var refusalID string
	require.NoError(t, e.db.Pool.QueryRow(e.db.AdminContext(), `SELECT id::text FROM cat_refusal_reasons WHERE name='Дорого'`).Scan(&refusalID))

	// Repair request with 1 declined estimate line + 1 deferred line (which becomes actual recommendation).
	rrRef := send(t, e.manager, 201, http.MethodPost, "/document/repair-request", fields{
		"number":         "ZR-REF-01",
		"date":           "2026-08-10T10:00:00Z",
		"organizationId": e.organization,
		"clientName":     "Клиент Тестов",
		"vehicleId":      e.car,
		"advisorId":      e.advisor,
		"currencyId":     e.currency,
		"phone":          "+79008120123",
		"model":          "Golf",
		"reasons":        []fields{{"reasonCode": 1, "complaint": "Проверка"}},
		"lines": []fields{
			{"reasonCode": 1, "itemId": e.diagItem, "quantity": 1, "price": "1500", "decision": "declined", "refusalReasonId": refusalID},
			{"reasonCode": 1, "itemId": e.brakesItem, "quantity": 1, "price": "3000", "decision": "deferred"},
		},
	})
	require.NotEmpty(t, rrRef["id"])
	// Align decided_at timestamp into August 2026 window.
	e.exec(`UPDATE doc_repair_requests__lines SET decided_at = '2026-08-10T10:00:00Z' WHERE document_id = $1 AND decision = 'declined'`, rrRef["id"])

	// Manual decline of a separate recommendation.
	rrMan := send(t, e.manager, 201, http.MethodPost, "/document/repair-request", fields{
		"number":         "ZR-REF-02",
		"date":           "2026-08-11T10:00:00Z",
		"organizationId": e.organization,
		"clientName":     "Клиент Тестов",
		"vehicleId":      e.car,
		"advisorId":      e.advisor,
		"currencyId":     e.currency,
		"phone":          "+79008120123",
		"model":          "Golf",
		"reasons":        []fields{{"reasonCode": 1, "complaint": "Замена фильтра"}},
		"lines":          []fields{{"reasonCode": 1, "itemId": e.serviceItem, "quantity": 1, "price": "2000", "decision": "deferred"}},
	})
	require.NotEmpty(t, rrMan["id"])
	actualRecs := send(t, e.manager, 200, http.MethodPost, _a16RecsPath+"list/preview", fields{"vehicleId": e.car, "state": "actual"})["data"].(fields)["rows"].([]any)
	var manualRecID string
	for _, r := range actualRecs {
		if r.(fields)["itemId"] == e.serviceItem.String() {
			manualRecID = r.(fields)["id"].(string)
		}
	}
	require.NotEmpty(t, manualRecID)
	send(t, e.manager, 200, http.MethodPost, _a16RecsPath+"decline/run", fields{
		"recommendationId": manualRecID,
		"refusalReasonId":  refusalID,
		"comment":          "Отказ вручную",
	})
	// Align manual refusal timestamp into August 2026 window.
	e.exec(`UPDATE automotive_recommendation_events SET at = '2026-08-12T10:00:00Z' WHERE recommendation_id = $1 AND manual = TRUE`, manualRecID)

	// Cancelled booking + no_show booking + refused interaction in August 2026.
	aug15 := time.Date(2026, 8, 15, 10, 0, 0, 0, time.UTC)
	e.insertBooking(e.organization, e.customer, e.car, "RB-REF-CANC", aug15, aug15.Add(time.Hour), "cancelled", "Передумал")
	e.insertBooking(e.organization, e.customer, e.car, "RB-REF-NS", aug15.Add(2*time.Hour), aug15.Add(3*time.Hour), "no_show", "")
	e.exec(`INSERT INTO sys_customer_events (id, organization_id, created_at, channel, caller, phone, email, subject, customer_id, employee_id, goal, state, result, refusal, version)
		VALUES ($1, $2, '2026-08-14T10:00:00Z', 'phone', 'Клиент Тестов', '+79008120123', '', 'Спрос цены', $3, $4, '', 'refused', '', 'Слишком долго ждать', 1)`,
		id.New(), e.organization, e.customer, e.advisor)

	refQuery := fields{
		"select":  []string{"organization_id", "refusal_kind", "refusal_reason_id", "reason_text", "events_count"},
		"filters": fields{"from_date": "2026-08-01", "to_date": "2026-08-31"},
	}
	refResp := send(t, e.manager, 200, http.MethodPost, "/reports/"+content.RefusalReasonsReport, refQuery)
	kindCounts := map[string]int{}
	for _, r := range reportRows(t, refResp) {
		kindCounts[fmt.Sprint(r["refusal_kind"])] += int(r["events_count"].(float64))
	}
	require.Equal(t, 1, kindCounts["estimate_line_declined"])
	require.Equal(t, 1, kindCounts["recommendation_declined"], "estimate decline must NOT be double-counted as manual recommendation decline")
	require.Equal(t, 1, kindCounts["appointment_cancellation"])
	require.Equal(t, 1, kindCounts["appointment_no_show"])
	require.Equal(t, 1, kindCounts["interaction_refusal"])

	refDrill := send(t, e.manager, 200, http.MethodPost, "/reports/"+content.RefusalReasonsReport+"/drilldown", fields{
		"query":  refQuery,
		"column": "events_count",
		"row":    fields{"organization_id": e.organization.String(), "refusal_kind": "estimate_line_declined", "refusal_reason_id": refusalID, "reason_text": "Дорого"},
	})
	require.Equal(t, "1", fmt.Sprint(refDrill["total"]))

	// ----- Control example #8: Time in states (A 09:00 -> B 10:00 -> A 11:30 -> Closed 12:00, clipping, rename, missing history) -----
	woDur := e.insertWorkOrder(e.organization, e.customer, e.car, "ZN-DUR-01", time.Date(2026, 9, 10, 9, 0, 0, 0, time.UTC), _a16StateClosed, _a16RepairKindExpress, true, nil)
	// Work order with NO status history at all.
	_ = e.insertWorkOrder(e.organization, e.customer, e.car, "ZN-DUR-NOHIST", time.Date(2026, 9, 10, 9, 0, 0, 0, time.UTC), _a16StateWorking, _a16RepairKindExpress, true, nil)

	authorID := id.New()
	e.exec(`INSERT INTO reg_work_order_history (period, work_order_id, state_id, status, author_id) VALUES
		('2026-09-10T09:00:00Z', $1, $2, 'draft',       $5),
		('2026-09-10T10:00:00Z', $1, $3, 'in_progress', $5),
		('2026-09-10T11:30:00Z', $1, $2, 'draft',       $5),
		('2026-09-10T12:00:00Z', $1, $4, 'closed',      $5)`,
		woDur, _a16StateAccepted, _a16StateWorking, _a16StateClosed, authorID)

	// Full day: State A (Accepted) = 60 + 30 = 90 min, State B (Working) = 90 min.
	durFullQuery := fields{
		"select":  []string{"organization_id", "entity_kind", "state_key", "state_label", "entries_count", "duration_minutes"},
		"filters": fields{"from_date": "2026-09-10T00:00:00Z", "to_date": "2026-09-10T23:59:59Z", "entity_kind": "work_order"},
	}
	durFull := send(t, e.manager, 200, http.MethodPost, "/reports/"+content.TimeInStatesReport, durFullQuery)
	durByState := map[string]fields{}
	for _, r := range reportRows(t, durFull) {
		durByState[fmt.Sprint(r["state_key"])] = r
	}
	require.EqualValues(t, 90, durByState[_a16StateAccepted]["duration_minutes"], "re-entry into State A must sum to 90 min")
	require.EqualValues(t, 2, durByState[_a16StateAccepted]["entries_count"])
	require.EqualValues(t, 90, durByState[_a16StateWorking]["duration_minutes"], "State B must be 90 min")

	// Clipped period 10:30..12:00: State A = 30 min, State B = 60 min!
	durClipped := send(t, e.manager, 200, http.MethodPost, "/reports/"+content.TimeInStatesReport, fields{
		"select":  []string{"state_key", "duration_minutes"},
		"filters": fields{"from_date": "2026-09-10T10:30:00Z", "to_date": "2026-09-10T12:00:00Z", "entity_kind": "work_order"},
	})
	clipByState := map[string]fields{}
	for _, r := range reportRows(t, durClipped) {
		clipByState[fmt.Sprint(r["state_key"])] = r
	}
	require.EqualValues(t, 30, clipByState[_a16StateAccepted]["duration_minutes"])
	require.EqualValues(t, 60, clipByState[_a16StateWorking]["duration_minutes"])

	// Rename State A in cat_work_order_states -> same state_id, new label, still 90 min!
	e.exec(`UPDATE cat_work_order_states SET name = 'Приёмка (переименовано)' WHERE id = $1`, _a16StateAccepted)
	durRenamed := send(t, e.manager, 200, http.MethodPost, "/reports/"+content.TimeInStatesReport, durFullQuery)
	var foundRenamed bool
	for _, r := range reportRows(t, durRenamed) {
		if fmt.Sprint(r["state_key"]) == _a16StateAccepted {
			foundRenamed = true
			require.Equal(t, "Приёмка (переименовано)", r["state_label"])
			require.EqualValues(t, 90, r["duration_minutes"])
		}
	}
	require.True(t, foundRenamed)

	// Missing history returns NULL duration (not 0).
	durMissing := send(t, e.manager, 200, http.MethodPost, "/reports/"+content.TimeInStatesReport, fields{
		"select":  []string{"state_key", "history_available", "duration_minutes"},
		"filters": fields{"from_date": "2026-09-10T00:00:00Z", "to_date": "2026-09-10T23:59:59Z", "entity_kind": "work_order", "include_missing_history": true},
	})
	var sawMissing bool
	for _, r := range reportRows(t, durMissing) {
		if r["history_available"] == false {
			sawMissing = true
			require.Nil(t, r["duration_minutes"], "missing history must have NULL duration, never 0")
		}
	}
	require.True(t, sawMissing)

	// Time-in-states drill-down returns the 2 intervals for State A summing to 90 minutes (using default visible state_label!).
	durDrill := send(t, e.manager, 200, http.MethodPost, "/reports/"+content.TimeInStatesReport+"/drilldown", fields{
		"query":  durFullQuery,
		"column": "duration_minutes",
		"row":    fields{"organization_id": e.organization.String(), "entity_kind": "work_order", "state_label": "Приёмка (переименовано)"},
	})
	require.Equal(t, "90", fmt.Sprint(durDrill["total"]))
	require.Len(t, reportRows(t, durDrill), 2)
}

// ============================================================================
// 5. Reliability (failed_before_send retry vs outcome_unknown no auto-retry,
//    lease recovery), RBAC matrix, functional option toggling & re-enablement,
//    and multi-tenant isolation.
// ============================================================================
func TestA16ReliabilityRBACOptionsAndMultiTenant(t *testing.T) {
	e := openA16(t)
	e.setContact(e.organization, e.customer, "rel.client@example.test", "email", "granted")
	e.setClock(time.Date(2026, 4, 10, 10, 0, 0, 0, e.msk))

	e.saveRule(fields{
		"organizationId":      e.organization,
		"kind":                "visit",
		"name":                "Надёжность визита",
		"enabled":             true,
		"timeZone":            "Europe/Moscow",
		"leadHours":           24,
		"maxTransportRetries": 2,
		"channel":             "email",
		"deliveryMode":        "client_email",
		"emailAccountId":      e.emailAccID,
		"responsibleMode":     "organization_managers",
	})

	t.Run("smtp_failed_before_send_retries_while_unknown_requires_manual_reconcile", func(t *testing.T) {
		apr15 := time.Date(2026, 4, 15, 10, 0, 0, 0, e.msk)
		bFail := e.insertBooking(e.organization, e.customer, e.car, "RB-REL-FAIL", apr15, apr15.Add(time.Hour), "confirmed", "")
		require.NoError(t, e.engine.SyncAppointment(e.sysCtx(), bFail))

		// Mode reject_rcpt -> OutcomeFailedBeforeSend -> retry_scheduled!
		e.smtp.setMode("reject_rcpt")
		e.setClock(apr15.Add(-23 * time.Hour))
		_, err := e.engine.ProcessDueBatch(e.sysCtx(), "w-fail", 10)
		require.NoError(t, err)
		tkFail := e.listTasks(reminder_repo.TaskFilter{BasisType: reminder.BasisBooking, BasisID: &bFail})
		require.Equal(t, reminder.StatusRetryScheduled, tkFail[0].Status)

		// Mode drop_after_data -> OutcomeUnknown -> NO automatic retry!
		e.smtp.reset()
		e.smtp.setMode("drop_after_data")
		apr18 := time.Date(2026, 4, 18, 10, 0, 0, 0, e.msk)
		e.setClock(time.Date(2026, 4, 10, 10, 0, 0, 0, e.msk))
		bUnk := e.insertBooking(e.organization, e.customer, e.car, "RB-REL-UNK", apr18, apr18.Add(time.Hour), "confirmed", "")
		require.NoError(t, e.engine.SyncAppointment(e.sysCtx(), bUnk))
		e.setClock(apr18.Add(-23 * time.Hour))
		_, err = e.engine.ProcessDueBatch(e.sysCtx(), "w-unk", 10)
		require.NoError(t, err)

		tkUnk := e.listTasks(reminder_repo.TaskFilter{BasisType: reminder.BasisBooking, BasisID: &bUnk})
		require.Equal(t, reminder.StatusOutcomeUnknown, tkUnk[0].Status)
		require.Len(t, e.smtp.mails(), 1)

		// Subsequent worker ticks MUST NOT re-send an outcome_unknown task!
		e.smtp.setMode("ok")
		e.setClock(apr18.Add(-20 * time.Hour))
		_, err = e.engine.ProcessDueBatch(e.sysCtx(), "w-unk-2", 10)
		require.NoError(t, err)
		require.Len(t, e.smtp.mails(), 1, "outcome_unknown must never be auto-retried")

		// Manual reconcile resolves outcome_unknown -> sent.
		send(t, e.manager, 200, http.MethodPost, _a16RemindersPath+"resolve_unknown/run", fields{
			"taskId":     tkUnk[0].ID,
			"version":    tkUnk[0].Version,
			"resolution": "confirm_sent",
			"note":       "Проверено в логах почтового сервера",
		})
		resolved, err := reminder_repo.GetTask(e.sysCtx(), tkUnk[0].ID)
		require.NoError(t, err)
		require.Equal(t, reminder.StatusSent, resolved.Status)
	})

	t.Run("expired_lease_recovery_separates_claimed_and_sending", func(t *testing.T) {
		e.setClock(time.Date(2026, 4, 10, 10, 0, 0, 0, e.msk))
		apr20 := time.Date(2026, 4, 20, 10, 0, 0, 0, e.msk)
		bClaim := e.insertBooking(e.organization, e.customer, e.car, "RB-LEASE-C", apr20, apr20.Add(time.Hour), "confirmed", "")
		bSend := e.insertBooking(e.organization, e.customer, e.car, "RB-LEASE-S", apr20, apr20.Add(time.Hour), "confirmed", "")
		require.NoError(t, e.engine.SyncAppointment(e.sysCtx(), bClaim))
		require.NoError(t, e.engine.SyncAppointment(e.sysCtx(), bSend))

		cTasks := e.listTasks(reminder_repo.TaskFilter{BasisType: reminder.BasisBooking, BasisID: &bClaim})
		sTasks := e.listTasks(reminder_repo.TaskFilter{BasisType: reminder.BasisBooking, BasisID: &bSend})
		expired := time.Date(2026, 4, 19, 9, 0, 0, 0, e.msk)
		e.exec(`UPDATE automotive_reminder_tasks SET status='claimed', lease_until=$2 WHERE id=$1`, cTasks[0].ID, expired)
		e.exec(`UPDATE automotive_reminder_tasks SET status='sending', lease_until=$2 WHERE id=$1`, sTasks[0].ID, expired)

		reclaimed, markedUnknown, err := reminder_repo.RecoverExpiredLeases(e.sysCtx(), time.Date(2026, 4, 19, 10, 0, 0, 0, e.msk))
		require.NoError(t, err)
		require.Equal(t, int64(1), reclaimed)
		require.Equal(t, int64(1), markedUnknown)

		cAfter, _ := reminder_repo.GetTask(e.sysCtx(), cTasks[0].ID)
		sAfter, _ := reminder_repo.GetTask(e.sysCtx(), sTasks[0].ID)
		require.Equal(t, reminder.StatusScheduled, cAfter.Status)
		require.Equal(t, reminder.StatusOutcomeUnknown, sAfter.Status)
	})

	t.Run("rbac_matrix_manager_accountant_mechanic", func(t *testing.T) {
		// Manager has full access.
		send(t, e.manager, 200, http.MethodPost, _a16RemindersPath+"overview/preview", fields{})
		for _, rep := range []string{content.ConversionReport, content.RepeatClientsReport, content.LostClientsReport, content.RefusalReasonsReport, content.TimeInStatesReport} {
			send(t, e.manager, 200, http.MethodPost, "/reports/"+rep, fields{})
		}

		// Accountant: 403 on reminders, conversion, refusals; 200 on repeat, lost, time-in-states!
		send(t, e.accountant, 403, http.MethodPost, _a16RemindersPath+"overview/preview", fields{})
		send(t, e.accountant, 403, http.MethodPost, "/reports/"+content.ConversionReport, fields{})
		send(t, e.accountant, 403, http.MethodPost, "/reports/"+content.RefusalReasonsReport, fields{})
		send(t, e.accountant, 200, http.MethodPost, "/reports/"+content.RepeatClientsReport, fields{})
		send(t, e.accountant, 200, http.MethodPost, "/reports/"+content.LostClientsReport, fields{})
		send(t, e.accountant, 200, http.MethodPost, "/reports/"+content.TimeInStatesReport, fields{})

		// Mechanic: 403 on reminders and ALL 5 analytics reports!
		send(t, e.mechanic, 403, http.MethodPost, _a16RemindersPath+"overview/preview", fields{})
		for _, rep := range []string{content.ConversionReport, content.RepeatClientsReport, content.LostClientsReport, content.RefusalReasonsReport, content.TimeInStatesReport} {
			send(t, e.mechanic, 403, http.MethodPost, "/reports/"+rep, fields{})
		}
	})

	t.Run("options_toggle_and_reenablement_guard", func(t *testing.T) {
		// Complete remaining test bookings so resource_scheduling can be disabled cleanly.
		e.exec(`UPDATE doc_resource_bookings SET status = 'completed' WHERE status IN ('draft', 'confirmed', 'in_progress')`)
		// Turn off resource_scheduling: reminders overview works with schedulingEnabled=false.
		e.setOption("resource_scheduling", false)
		ov := send(t, e.manager, 200, http.MethodPost, _a16RemindersPath+"overview/preview", fields{})["data"].(fields)
		require.Equal(t, false, ov["schedulingEnabled"])

		// Turn off auto_service: reminders and all 5 reports return 422 OPTION_DISABLED.
		e.setOption("auto_service", false)
		st, body := e.manager(http.MethodPost, _a16RemindersPath+"overview/preview", `{}`)
		require.Equal(t, 422, st, body)
		require.Equal(t, "OPTION_DISABLED", body["code"])
		for _, rep := range []string{content.ConversionReport, content.RepeatClientsReport, content.LostClientsReport, content.RefusalReasonsReport, content.TimeInStatesReport} {
			st, b := e.manager(http.MethodPost, "/reports/"+rep, `{}`)
			require.Equal(t, 422, st, "%s: %v", rep, b)
			require.Equal(t, "OPTION_DISABLED", b["code"])
		}

		// Re-enable options: runtime records re-enablement timestamp and stale reminders are not blasted.
		e.setOption("auto_service", true)
		e.setOption("resource_scheduling", true)
		_, err := e.engine.ReconcileAll(e.sysCtx(), nil)
		require.NoError(t, err)
	})

	t.Run("multi_tenant_isolation", func(t *testing.T) {
		e2 := openA16(t)
		e.setLostClientDays(45)
		e2.setLostClientDays(180)

		cfg1, err := service_analytics.Settings.Get(e.db.AdminContext())
		require.NoError(t, err)
		cfg2, err := service_analytics.Settings.Get(e2.db.AdminContext())
		require.NoError(t, err)
		require.Equal(t, 45, cfg1.LostClientDays)
		require.Equal(t, 180, cfg2.LostClientDays)

		// Rules created in tenant 1 do not exist in tenant 2.
		r1, err := reminder_repo.ListRules(e.sysCtx(), nil, nil)
		require.NoError(t, err)
		r2, err := reminder_repo.ListRules(e2.sysCtx(), nil, nil)
		require.NoError(t, err)
		require.NotEmpty(t, r1)
		require.Empty(t, r2)
	})
}
