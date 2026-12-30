// Package interaction_repo stores the private queue and address book. All
// writes use the command executor's transaction, including event history.
package interaction_repo

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/alex-bogatiuk/metapus/configurations/trade/domain/interaction"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/appctx"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/apperror"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/eventlog"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/id"
	"github.com/alex-bogatiuk/metapus/pkg/sdk/postgres"
)

// A conflicting insert waits for the winner. The next statement gets its
// committed identity under READ COMMITTED, never the first request's payload.
func Reserve(ctx context.Context, source, message string, key id.ID) (id.ID, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	tag, err := q.Exec(ctx, `INSERT INTO sys_customer_messages(source,message_id,event_id) VALUES($1,$2,$3) ON CONFLICT(source,message_id) DO NOTHING`, source, message, key)
	if err != nil || tag.RowsAffected() == 1 {
		return key, err
	}
	var existing id.ID
	err = q.QueryRow(ctx, "SELECT event_id FROM sys_customer_messages WHERE source=$1 AND message_id=$2", source, message).Scan(&existing)
	return existing, err
}

func Events(ctx context.Context, key, before, customer *id.ID, filter string) ([]interaction.Event, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `SELECT * FROM sys_customer_events
 WHERE ($1::uuid IS NULL OR id=$1) AND ($2::uuid IS NULL OR id<$2)
 AND ($3::uuid IS NULL OR customer_id=$3)
 AND ($4='' OR state=$4 OR ($4='queue' AND employee_id IS NULL AND state='open'))
 ORDER BY id DESC LIMIT 100`, key, before, customer, filter)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[interaction.Event])
}

func SaveEvent(ctx context.Context, e interaction.Event) error {
	return SaveEventTransition(ctx, e, "", time.Now().UTC())
}

// SaveEventTransition persists e and records a factual transition row in
// sys_customer_event_state_history when created or when state changes.
func SaveEventTransition(ctx context.Context, e interaction.Event, previousState string, changedAt time.Time) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var author *id.ID
	if u, err := id.Parse(appctx.GetUserID(ctx)); err == nil && !id.IsNil(u) {
		author = &u
	}
	if e.Version == 1 {
		_, err := q.Exec(ctx, `INSERT INTO sys_customer_events(id,organization_id,created_at,channel,caller,phone,email,subject,customer_id,goal,state,result,refusal,version)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'','open','','',1)`, e.ID, e.OrganizationID, e.CreatedAt, e.Channel, e.Caller, e.Phone, e.Email, e.Subject, e.CustomerID)
		if err != nil {
			return err
		}
		at := e.CreatedAt
		if at.IsZero() {
			at = changedAt
		}
		_, err = q.Exec(ctx, `INSERT INTO sys_customer_event_state_history(id,event_id,state,previous_state,changed_at,changed_by) VALUES($1,$2,$3,NULL,$4,$5)`,
			id.New(), e.ID, e.State, at, author)
		return err
	}
	tag, err := q.Exec(ctx, `UPDATE sys_customer_events SET customer_id=$2,contact_id=$3,employee_id=$4,goal=$5,due_at=$6,state=$7,result=$8,refusal=$9,version=$10 WHERE id=$1 AND version=$10-1`, e.ID, e.CustomerID, e.ContactID, e.EmployeeID, e.Goal, e.DueAt, e.State, e.Result, e.Refusal, e.Version)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return apperror.NewConcurrentModification("Обращение", e.ID)
	}
	if previousState != "" && previousState != e.State {
		if changedAt.IsZero() {
			changedAt = time.Now().UTC()
		}
		_, err = q.Exec(ctx, `INSERT INTO sys_customer_event_state_history(id,event_id,state,previous_state,changed_at,changed_by) VALUES($1,$2,$3,$4,$5,$6)`,
			id.New(), e.ID, e.State, previousState, changedAt, author)
		return err
	}
	return nil
}

// EventStateChange is one factual state transition of a customer interaction.
type EventStateChange struct {
	ID            id.ID
	EventID       id.ID
	State         string
	PreviousState string
	ChangedAt     time.Time
	ChangedBy     *id.ID
}

// EventStateHistory returns chronological state transitions for the given event IDs.
func EventStateHistory(ctx context.Context, eventIDs []id.ID) (map[id.ID][]EventStateChange, error) {
	result := make(map[id.ID][]EventStateChange, len(eventIDs))
	if len(eventIDs) == 0 {
		return result, nil
	}
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `
		SELECT id, event_id, state, COALESCE(previous_state, ''), changed_at, changed_by
		FROM sys_customer_event_state_history
		WHERE event_id = ANY($1)
		ORDER BY event_id, changed_at, id
	`, eventIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var c EventStateChange
		if err := rows.Scan(&c.ID, &c.EventID, &c.State, &c.PreviousState, &c.ChangedAt, &c.ChangedBy); err != nil {
			return nil, err
		}
		result[c.EventID] = append(result[c.EventID], c)
	}
	return result, rows.Err()
}

// LookupContact fetches either an explicit contact person (when contactID != nil)
// or the principal communication profile of (organizationID, customerID).
func LookupContact(ctx context.Context, orgID, customerID id.ID, contactID *id.ID) (*interaction.Contact, error) {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	var (
		rows pgx.Rows
		err  error
	)
	if contactID != nil && !id.IsNil(*contactID) {
		rows, err = q.Query(ctx, `SELECT * FROM sys_customer_contacts WHERE organization_id=$1 AND customer_id=$2 AND id=$3`, orgID, customerID, *contactID)
	} else {
		rows, err = q.Query(ctx, `SELECT * FROM sys_customer_contacts WHERE organization_id=$1 AND customer_id=$2 AND principal=TRUE`, orgID, customerID)
	}
	if err != nil {
		return nil, err
	}
	c, err := pgx.CollectOneRow(rows, pgx.RowToStructByName[interaction.Contact])
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func Contacts(ctx context.Context, org, customer id.ID) ([]interaction.Contact, error) {
	return CustomerContacts(ctx, customer, &org)
}

func CustomerContacts(ctx context.Context, customer id.ID, org *id.ID) ([]interaction.Contact, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `SELECT * FROM sys_customer_contacts WHERE customer_id=$1 AND ($2::uuid IS NULL OR organization_id=$2) ORDER BY organization_id,principal DESC,name,id`, customer, org)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByName[interaction.Contact])
}

func Contact(ctx context.Context, org, customer, key id.ID) (interaction.Contact, error) {
	rows, err := postgres.MustGetTxManager(ctx).GetQuerier(ctx).Query(ctx, `SELECT * FROM sys_customer_contacts WHERE organization_id=$1 AND customer_id=$2 AND id=$3`, org, customer, key)
	if err != nil {
		return interaction.Contact{}, err
	}
	c, err := pgx.CollectOneRow(rows, pgx.RowToStructByName[interaction.Contact])
	if errors.Is(err, pgx.ErrNoRows) {
		return c, apperror.NewForbidden("Контакт недоступен")
	}
	return c, err
}

func SaveContact(ctx context.Context, c interaction.Contact) error {
	q := postgres.MustGetTxManager(ctx).GetQuerier(ctx)
	if c.Version == 1 {
		tag, err := q.Exec(ctx, `INSERT INTO sys_customer_contacts(id,organization_id,customer_id,principal,name,phone,email,preferred,phone_consent,email_consent,sms_consent,version)
 VALUES($1,$2,$3,$4,$5,$6,$7,'','','','',1) ON CONFLICT DO NOTHING`, c.ID, c.OrganizationID, c.CustomerID, c.Principal, c.Name, c.Phone, c.Email)
		if err == nil && tag.RowsAffected() == 0 {
			return apperror.NewConcurrentModification("Контакт", c.ID)
		}
		return err
	}
	tag, err := q.Exec(ctx, `UPDATE sys_customer_contacts SET name=$2,phone=$3,email=$4,preferred=$5,phone_consent=$6,email_consent=$7,sms_consent=$8,version=$9 WHERE id=$1 AND version=$9-1`, c.ID, c.Name, c.Phone, c.Email, c.Preferred, c.PhoneConsent, c.EmailConsent, c.SMSConsent, c.Version)
	if err == nil && tag.RowsAffected() != 1 {
		return apperror.NewConcurrentModification("Контакт", c.ID)
	}
	return err
}

const _change eventlog.EventType = "customer.interaction"

type Entry struct {
	At     time.Time `json:"at"`
	Actor  string    `json:"actor"`
	Action string    `json:"action"`
	Detail string    `json:"detail"`
}

func Record(ctx context.Context, kind string, key id.ID, version int, action, detail string) error {
	return postgres.NewEventLogRepo().Write(ctx, eventlog.Event{EventType: _change, Category: eventlog.CategoryData, Severity: eventlog.SeverityInfo, Source: "trade", EntityType: kind, EntityID: &key, UserID: appctx.GetUserID(ctx), Message: "Работа с клиентом", Changes: map[string]any{"version": strconv.Itoa(version), "action": action, "detail": detail}})
}

func History(ctx context.Context, kind string, key id.ID, version int) ([]Entry, error) {
	events, err := postgres.NewEventLogRepo().ListChanges(ctx, _change, kind, key, version)
	if err != nil {
		return nil, err
	}
	entries := make([]Entry, 0, len(events))
	for _, event := range events {
		// A parallel link or note may have committed between reading
		// the authorized version and this READ COMMITTED query.
		raw, _ := event.Changes["version"].(string)
		revision, err := strconv.Atoi(raw)
		if err != nil || revision > version {
			return nil, apperror.NewConcurrentModification("История", key)
		}
		action, _ := event.Changes["action"].(string)
		detail, _ := event.Changes["detail"].(string)
		entries = append(entries, Entry{event.CreatedAt, event.UserID, action, detail})
	}
	return entries, nil
}
