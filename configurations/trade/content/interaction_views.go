package content

import (
	"context"
	"slices"
	"strings"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/interaction"
	repo "github.com/alex-bogatiuk/metapus/configurations/trade/infrastructure/storage/postgres/interaction_repo"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/processing"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/readaccess"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/security"
)

func unavailable() error {
	return apperror.NewForbidden("Нет доступа к записи или её полям")
}

func allows(ctx context.Context, key, action string, fields ...string) bool {
	if policy := security.GetFieldPolicy(ctx, key, action); policy != nil {
		for _, field := range fields {
			if !policy.IsFieldAllowed(field) {
				return false
			}
		}
	}
	return true
}

// Private records are projected as a whole. A hidden value must not escape
// through a search predicate, a note or an earlier value in the timeline.
func recordAccess[T interface{ GetRLSDimensions() map[string]string }](ctx context.Context, key string, row T, action string, fields ...string) error {
	reads, ok := readaccess.FromContext(ctx)
	if !ok || security.CheckRLSAccess(ctx, key, row) != nil {
		return unavailable()
	}
	check := func(op string) bool {
		if len(security.GetApplicableRules(ctx, key, op)) == 0 {
			return true
		}
		return reads.PolicyEngine() != nil && security.CheckCELPolicy(ctx, reads.PolicyEngine(), key, op, row) == nil
	}
	if !check("read") || !allows(ctx, key, "read", fields...) {
		return unavailable()
	}
	if action != "read" && (security.GetDataScope(ctx).CanMutate() != nil || !check(action) || !allows(ctx, key, "write", fields...)) {
		return unavailable()
	}
	return nil
}

func eventAccess(ctx context.Context, e interaction.Event, action string) error {
	return recordAccess(ctx, interaction.EventKey, e, action, "id", "organization_id", "created_at", "channel", "caller", "phone", "email", "subject", "customer_id", "contact_id", "employee_id", "goal", "due_at", "state", "result", "refusal", "version")
}

func contactAccess(ctx context.Context, c interaction.Contact, action string) error {
	if _, err := eventName(ctx, "organization", c.OrganizationID); err != nil {
		return err
	}
	if _, err := eventName(ctx, "counterparty", c.CustomerID); err != nil {
		return err
	}
	return contactFields(ctx, c, action)
}

func contactFields(ctx context.Context, c interaction.Contact, action string) error {
	return recordAccess(ctx, interaction.ContactKey, c, action, "id", "organization_id", "customer_id", "principal", "name", "phone", "email", "preferred", "phone_consent", "email_consent", "sms_consent", "version")
}

func canInteractions(ctx context.Context) bool {
	u := appctx.GetUser(ctx)
	return u != nil && (u.IsAdmin || slices.Contains(u.Permissions, "processing:customer_events:run"))
}

func canContacts(ctx context.Context) bool {
	u := appctx.GetUser(ctx)
	return u != nil && (u.IsAdmin || slices.Contains(u.Permissions, "processing:customer_events:contacts"))
}

// Load display names in bounded batches through the same authorization
// pipeline as point reads. A missing projection never falls back to raw SQL.
type eventNames map[string]map[id.ID]string

func eventReferences(ctx context.Context, rows []interaction.Event) (eventNames, error) {
	refs := map[string][]id.ID{}
	for _, e := range rows {
		refs["organization"] = append(refs["organization"], e.OrganizationID)
		if e.CustomerID != nil {
			refs["counterparty"] = append(refs["counterparty"], *e.CustomerID)
		}
		if e.EmployeeID != nil {
			refs["employee"] = append(refs["employee"], *e.EmployeeID)
		}
	}
	names := make(eventNames, len(refs))
	for kind, keys := range refs {
		values, err := interactionNames(ctx, kind, keys)
		if err != nil {
			return nil, err
		}
		names[kind] = values
	}
	return names, nil
}

func interactionNames(ctx context.Context, key string, keys []id.ID) (map[id.ID]string, error) {
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return nil, unavailable()
	}
	if !allows(ctx, key, "read", "name", "is_folder") || key == "counterparty" && !allows(ctx, key, "read", "phone", "email", "contact_person") {
		return nil, nil
	}
	rows, err := reads.ReadIDs(ctx, key, keys)
	if apperror.IsForbidden(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	names := make(map[id.ID]string, len(rows))
	for _, row := range rows {
		if row.Fields["isFolder"] != true {
			names[row.ID], _ = row.Fields["name"].(string)
		}
	}
	return names, nil
}

func eventName(ctx context.Context, key string, uid id.ID) (string, error) {
	names, err := interactionNames(ctx, key, []id.ID{uid})
	if err != nil {
		return "", err
	}
	if names[uid] == "" {
		return "", unavailable()
	}
	return names[uid], nil
}

// InteractionView is an authorized projection of a customer interaction.
type InteractionView struct {
	interaction.Event
	Organization string       `json:"organization"`
	Customer     string       `json:"customer"`
	Employee     string       `json:"employee"`
	Person       string       `json:"person"`
	History      []repo.Entry `json:"history"`
}

func projectEvent(ctx context.Context, e interaction.Event) (InteractionView, error) {
	names, err := eventReferences(ctx, []interaction.Event{e})
	if err != nil {
		return InteractionView{}, err
	}
	return names.project(ctx, e)
}

func (names eventNames) project(ctx context.Context, e interaction.Event) (InteractionView, error) {
	v := InteractionView{Event: e, History: []repo.Entry{}, Organization: names["organization"][e.OrganizationID]}
	if err := eventAccess(ctx, e, "read"); err != nil {
		return v, err
	}
	if e.CustomerID != nil {
		v.Customer = names["counterparty"][*e.CustomerID]
	}
	if e.EmployeeID != nil {
		v.Employee = names["employee"][*e.EmployeeID]
	}
	if v.Organization == "" || e.CustomerID != nil && v.Customer == "" || e.EmployeeID != nil && v.Employee == "" {
		return v, unavailable()
	}
	if e.ContactID != nil {
		if !canContacts(ctx) || e.CustomerID == nil {
			return v, unavailable()
		}
		c, err := repo.Contact(ctx, e.OrganizationID, *e.CustomerID, *e.ContactID)
		if err != nil {
			return v, err
		}
		if c.Principal {
			return v, unavailable()
		}
		if err := contactFields(ctx, c, "read"); err != nil {
			return v, err
		}
		v.Person = c.Name
	}
	return v, nil
}

func authorizeEventWrite(ctx context.Context, e interaction.Event, op string) error {
	if err := eventAccess(ctx, e, op); err != nil {
		return err
	}
	_, err := projectEvent(ctx, e)
	return err
}

func getEvent(ctx context.Context, key *id.ID) (InteractionView, error) {
	if key == nil {
		return InteractionView{}, apperror.NewValidation("Выберите обращение")
	}
	rows, err := repo.Events(ctx, key, nil, nil, "")
	if err != nil {
		return InteractionView{}, err
	}
	if len(rows) == 0 {
		return InteractionView{}, unavailable()
	}
	return projectEvent(ctx, rows[0])
}

// ReadInteraction returns an authorized view of one interaction for an add-on
// command. The caller must hold processing:customer_events:run and pass all
// RLS, CEL and field-policy checks of the event and its linked references.
func ReadInteraction(ctx context.Context, eventID id.ID) (InteractionView, error) {
	if !canInteractions(ctx) {
		return InteractionView{}, unavailable()
	}
	return getEvent(ctx, &eventID)
}

// CustomerInteractions returns recent authorized interactions of one customer
// (optionally restricted to one organization).
func CustomerInteractions(ctx context.Context, customerID id.ID, organizationID *id.ID, limit int) ([]InteractionView, error) {
	if !canInteractions(ctx) {
		return nil, unavailable()
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	items := make([]InteractionView, 0, limit)
	var before *id.ID
	for len(items) < limit {
		rows, err := repo.Events(ctx, nil, before, &customerID, "")
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			break
		}
		names, err := eventReferences(ctx, rows)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			if organizationID != nil && row.OrganizationID != *organizationID {
				continue
			}
			v, err := names.project(ctx, row)
			if apperror.IsForbidden(err) {
				continue
			}
			if err != nil {
				return nil, err
			}
			items = append(items, v)
			if len(items) == limit {
				break
			}
		}
		if len(rows) < 100 {
			break
		}
		last := rows[len(rows)-1].ID
		before = &last
	}
	return items, nil
}

func eventDetail(ctx context.Context, p eventParams) (processing.Result, error) {
	v, err := getEvent(ctx, p.EventID)
	if err != nil {
		return processing.Result{}, err
	}
	if allows(ctx, interaction.EventKey, "read", "history") {
		entries, err := repo.History(ctx, interaction.EventKey, v.ID, v.Version)
		if err != nil {
			return processing.Result{}, err
		}
		for _, entry := range entries {
			if entry.Action == "note" && !allows(ctx, interaction.EventKey, "read", "note") {
				continue
			}
			if entry.Action == "assign" {
				uid, err := id.Parse(entry.Detail)
				if err != nil {
					return processing.Result{}, err
				}
				if !security.GetDataScope(ctx).CanAccessRecord(interaction.EventKey, map[string]string{"employee": uid.String()}) {
					continue
				}
				entry.Detail, err = eventName(ctx, "employee", uid)
				if err != nil {
					continue
				}
			}
			v.History = append(v.History, entry)
		}
	}
	return processing.Output("Обращение", v)
}

type eventPage struct {
	Items []InteractionView `json:"items"`
	Next  *id.ID            `json:"next"`
}

func eventList(ctx context.Context, p eventParams) (processing.Result, error) {
	var out processing.Result
	if !slices.Contains([]string{"", "queue", "open", "done", "refused", "cancelled"}, p.Filter) {
		return out, apperror.NewValidation("Проверьте отбор")
	}
	query := strings.ToLower(strings.TrimSpace(p.Query))
	page := eventPage{Items: make([]InteractionView, 0, 30)}
	for {
		rows, err := repo.Events(ctx, nil, p.Before, p.CustomerID, p.Filter)
		if err != nil {
			return out, err
		}
		names, err := eventReferences(ctx, rows)
		if err != nil {
			return out, err
		}
		for _, row := range rows {
			v, err := names.project(ctx, row)
			if apperror.IsForbidden(err) {
				continue
			}
			if err != nil {
				return out, err
			}
			if query != "" && !strings.Contains(strings.ToLower(strings.Join([]string{v.Customer, v.Caller, v.Phone, v.Email, v.Subject, v.Employee, v.Person, v.Goal}, " ")), query) {
				continue
			}
			if len(page.Items) == 30 {
				page.Next = &page.Items[len(page.Items)-1].ID
				return processing.Output("Обращения", page)
			}
			page.Items = append(page.Items, v)
		}
		if len(rows) < 100 {
			break
		}
		p.Before = &rows[len(rows)-1].ID
	}
	return processing.Output("Обращения", page)
}

// ContactView is an authorized communication profile of a customer or contact person.
type ContactView struct {
	interaction.Contact
	Organization string       `json:"organization,omitempty"`
	History      []repo.Entry `json:"history"`
}

// CustomerContacts returns authorized communication profiles and channel
// consents of one customer (optionally restricted to one organization).
func CustomerContacts(ctx context.Context, customerID id.ID, organizationID *id.ID) ([]ContactView, error) {
	if !canContacts(ctx) {
		return nil, unavailable()
	}
	rows, err := repo.CustomerContacts(ctx, customerID, organizationID)
	if err != nil {
		return nil, err
	}
	orgIDs := make([]id.ID, 0, len(rows))
	for _, c := range rows {
		orgIDs = append(orgIDs, c.OrganizationID)
	}
	orgNames, err := interactionNames(ctx, "organization", orgIDs)
	if err != nil {
		return nil, err
	}
	contacts := make([]ContactView, 0, len(rows))
	for _, c := range rows {
		if err := contactAccess(ctx, c, "read"); apperror.IsForbidden(err) {
			continue
		} else if err != nil {
			return nil, err
		}
		v := ContactView{Contact: c, Organization: orgNames[c.OrganizationID], History: []repo.Entry{}}
		if allows(ctx, interaction.ContactKey, "read", "history") {
			v.History, err = repo.History(ctx, interaction.ContactKey, c.ID, c.Version)
			if err != nil {
				return nil, err
			}
		}
		contacts = append(contacts, v)
	}
	return contacts, nil
}

// ContactChannelStatus classifies whether outbound contact via a specific
// channel is currently permitted for a (organization, customer[, contact]) profile.
type ContactChannelStatus string

const (
	ChannelAllowed        ContactChannelStatus = "allowed"
	ChannelNoContact      ContactChannelStatus = "no_contact"
	ChannelNoAddress      ContactChannelStatus = "no_address"
	ChannelConsentMissing ContactChannelStatus = "consent_missing"
	ChannelConsentDenied  ContactChannelStatus = "consent_denied"
	ChannelConsentRevoked ContactChannelStatus = "consent_revoked"
	ChannelForbidden      ContactChannelStatus = "forbidden"
)

// ResolvedContactChannel is the live consent-checked decision for one channel.
// Address is populated ONLY when Status == ChannelAllowed and the caller is
// authorized (or running in system worker scope); MaskedAddress is safe for UI
// and audit logs.
type ResolvedContactChannel struct {
	Status         ContactChannelStatus `json:"status"`
	Channel        string               `json:"channel"`
	ContactID      *id.ID               `json:"contactId,omitempty"`
	ContactVersion int                  `json:"contactVersion,omitempty"`
	ContactName    string               `json:"contactName,omitempty"`
	Principal      bool                 `json:"principal,omitempty"`
	Preferred      string               `json:"preferred,omitempty"`
	Address        string               `json:"-"`
	MaskedAddress  string               `json:"maskedAddress,omitempty"`
	ReasonMessage  string               `json:"reasonMessage,omitempty"`
}

// EvaluateContactChannel resolves the live contact profile for (orgID, customerID)
// (explicit contactID when set, otherwise the principal profile) and verifies
// active granted consent strictly for the requested channel ("email", "phone", "sms").
// A preferred channel never substitutes for granted consent.
//
// In user context, full customer_contact RBAC/RLS/CEL/FLS rules apply; when the
// caller lacks contact permissions, Status is ChannelForbidden and no address
// is returned. In system worker scope (security.GetDataScope(ctx).IsSystem()),
// live DB state is evaluated without user-session permissions.
func isSystemScope(ctx context.Context) bool {
	return appctx.GetUser(ctx) == nil && security.GetDataScope(ctx).CheckGranted() == nil
}

func EvaluateContactChannel(ctx context.Context, orgID, customerID id.ID, contactID *id.ID, channel string) (ResolvedContactChannel, error) {
	res := ResolvedContactChannel{Channel: channel}
	if channel != "email" && channel != "phone" && channel != "sms" {
		return res, apperror.NewValidation("Недопустимый канал связи").WithDetail("field", "channel")
	}
	isSystem := isSystemScope(ctx)
	if !isSystem && !canContacts(ctx) {
		res.Status = ChannelForbidden
		res.ReasonMessage = "Нет права на чтение контактов и согласий клиента"
		return res, nil
	}
	c, err := repo.LookupContact(ctx, orgID, customerID, contactID)
	if err != nil {
		return res, err
	}
	if c == nil {
		res.Status = ChannelNoContact
		if contactID != nil && !id.IsNil(*contactID) {
			res.ReasonMessage = "Выбранное контактное лицо не найдено у клиента в данной организации"
		} else {
			res.ReasonMessage = "Не заполнен профиль контактов клиента в данной организации"
		}
		return res, nil
	}
	if !isSystem {
		if err := contactAccess(ctx, *c, "read"); apperror.IsForbidden(err) {
			res.Status = ChannelForbidden
			res.ReasonMessage = "Нет доступа к профилю контактов клиента"
			return res, nil
		} else if err != nil {
			return res, err
		}
	}

	cid := c.ID
	res.ContactID = &cid
	res.ContactVersion = c.Version
	res.ContactName = c.Name
	res.Principal = c.Principal
	res.Preferred = c.Preferred

	var addr, consent string
	switch channel {
	case "email":
		addr, consent = strings.TrimSpace(c.Email), c.EmailConsent
	case "phone":
		addr, consent = strings.TrimSpace(c.Phone), c.PhoneConsent
	case "sms":
		addr, consent = strings.TrimSpace(c.Phone), c.SMSConsent
	}
	if addr == "" {
		res.Status = ChannelNoAddress
		res.ReasonMessage = "У клиента не указан адрес для выбранного канала связи"
		return res, nil
	}
	res.MaskedAddress = MaskChannelAddress(channel, addr)
	switch consent {
	case "granted":
		res.Status = ChannelAllowed
		res.Address = addr
		return res, nil
	case "denied":
		res.Status = ChannelConsentDenied
		res.ReasonMessage = "Клиент запретил отправку по выбранному каналу"
		return res, nil
	case "revoked":
		res.Status = ChannelConsentRevoked
		res.ReasonMessage = "Согласие на отправку по выбранному каналу отозвано"
		return res, nil
	default:
		res.Status = ChannelConsentMissing
		res.ReasonMessage = "Нет подтверждённого согласия клиента по выбранному каналу"
		return res, nil
	}
}

// MaskChannelAddress redacts an email or phone number for safe UI/audit display.
func MaskChannelAddress(channel, addr string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return ""
	}
	if channel == "email" {
		local, domain, ok := strings.Cut(addr, "@")
		if !ok {
			return "***"
		}
		runes := []rune(local)
		if len(runes) <= 2 {
			return string(runes[:1]) + "***@" + domain
		}
		return string(runes[:2]) + "***@" + domain
	}
	runes := []rune(addr)
	if len(runes) <= 4 {
		return "***"
	}
	return string(runes[:2]) + "***" + string(runes[len(runes)-2:])
}

// EventStateChange is a factual state transition of a customer interaction.
type EventStateChange = repo.EventStateChange

// CustomerEventStateHistory returns factual chronological state transitions for
// the given customer interaction IDs.
func CustomerEventStateHistory(ctx context.Context, eventIDs []id.ID) (map[id.ID][]EventStateChange, error) {
	return repo.EventStateHistory(ctx, eventIDs)
}

// EventPolicyAccess reports whether the current user has read access to
// customer_events and can read a specific interaction row for analytics
// (never granting contact-book access).
func CanReadInteractionAnalytics(ctx context.Context) bool {
	return isSystemScope(ctx) || canInteractions(ctx)
}

func contactList(ctx context.Context, p eventParams) (processing.Result, error) {
	if p.CustomerID == nil || p.OrganizationID == nil {
		return processing.Result{}, apperror.NewValidation("Укажите организацию и клиента")
	}
	contacts, err := CustomerContacts(ctx, *p.CustomerID, p.OrganizationID)
	if err != nil {
		return processing.Result{}, err
	}
	return processing.Output("Контакты", contacts)
}

type eventCandidate struct {
	ID   id.ID  `json:"id"`
	Name string `json:"name"`
	Code string `json:"code"`
}

func eventLookup(ctx context.Context, p eventParams) (processing.Result, error) {
	var out processing.Result
	reads, ok := readaccess.FromContext(ctx)
	if !ok {
		return out, unavailable()
	}
	cols := []string{"name", "code"}
	switch p.Action {
	case "counterparty":
		if strings.TrimSpace(p.Query) == "" {
			return out, apperror.NewValidation("Введите имя, код, ИНН, телефон или почту")
		}
		cols = append(cols, "inn", "phone", "email")
	case "organization", "employee":
	default:
		return out, apperror.NewValidation("Выберите справочник")
	}
	if _, err := reads.Require(ctx, p.Action); err != nil {
		return out, err
	}
	rows, err := reads.SearchEntities(ctx, []readaccess.SearchTarget{{Key: p.Action, SearchColumns: cols, DisplayColumns: []string{"name", "code", "is_folder"}}}, strings.TrimSpace(p.Query), 50)
	if err != nil {
		return out, err
	}
	items := make([]eventCandidate, 0, len(rows[0]))
	for _, r := range rows[0] {
		name, _ := r.Fields["name"].(string)
		code, _ := r.Fields["code"].(string)
		if name == "" || r.Fields["isFolder"] == true || !allows(ctx, p.Action, "read", "is_folder") {
			continue
		}
		if !security.GetDataScope(ctx).CanAccessRecord(interaction.EventKey, map[string]string{p.Action: r.ID.String()}) {
			continue
		}
		items = append(items, eventCandidate{r.ID, name, code})
	}
	return processing.Output("Варианты", items)
}
