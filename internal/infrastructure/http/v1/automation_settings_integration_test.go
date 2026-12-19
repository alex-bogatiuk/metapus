//go:build integration

package v1

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/require"

	appctx "github.com/alex-bogatiuk/metapus/internal/core/context"
	"github.com/alex-bogatiuk/metapus/internal/core/id"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/domain/automations"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/handlers"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/http/v1/middleware"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/storage/postgres/testsupport"
)

func TestAutomationSettings(t *testing.T) {
	db := testsupport.NewSecurityTenants(t)[0]
	ctx := db.Context(appctx.UserContext{UserID: id.New().String(), IsAdmin: true})
	accounts := postgres.NewAutomationAccountRepo()
	channels := postgres.NewAutomationChannelRepo()
	service := automations.NewSettingsService(accounts, channels)
	router := gin.New()
	router.Use(middleware.ErrorHandler())
	system := router.Group("/api/v1/system")
	base := handlers.NewBaseHandler()
	handlers.NewAutomationAccountHandler(base, accounts, accounts, service).RegisterRoutes(system)
	handlers.NewAutomationChannelHandler(base, channels, service).RegisterRoutes(system)
	handlers.NewAutomationMetaHandler(base, nil).RegisterRoutes(system)

	const accountPath = "/api/v1/system/automation-accounts"
	const channelPath = "/api/v1/system/automation-channels"
	request := func(method, path string, body any, status int, field string) *httptest.ResponseRecorder {
		t.Helper()
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(method, path, bytes.NewReader(raw)).WithContext(ctx)
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, req)
		require.Equal(t, status, w.Code, "%s %s: %s", method, path, w.Body.String())
		if field != "" {
			var result struct {
				Details struct {
					Field string `json:"field"`
				} `json:"details"`
			}
			require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
			require.Equal(t, field, result.Details.Field)
		}
		return w
	}
	createdID := func(w *httptest.ResponseRecorder) id.ID {
		t.Helper()
		var result struct {
			ID id.ID `json:"id"`
		}
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &result))
		require.False(t, id.IsNil(result.ID))
		return result.ID
	}

	badRocket := automations.CreateAccountRequest{Name: "Rocket", AccountType: automations.AccountRocketChat, Config: map[string]any{"user_id": "user"}, IsActive: true}
	request(http.MethodPost, accountPath, badRocket, 400, "config.base_url")
	request(http.MethodPost, accountPath, map[string]any{"name": "Rocket", "accountType": "rocketchat", "isActive": true}, 400, "config.base_url")
	request(http.MethodPost, accountPath, map[string]any{"name": "Rocket", "accountType": "rocketchat", "config": nil, "isActive": true}, 400, "config.base_url")
	all, err := accounts.List(ctx)
	require.NoError(t, err)
	require.Empty(t, all)
	goodRocket := badRocket
	goodRocket.Config = map[string]any{"base_url": "https://chat.internal", "user_id": "user"}
	rocket := createdID(request(http.MethodPost, accountPath, goodRocket, 201, ""))
	before, err := accounts.GetByID(ctx, rocket)
	require.NoError(t, err)
	request(http.MethodPut, accountPath+"/"+rocket.String(), automations.UpdateAccountRequest{Name: "changed", Config: badRocket.Config, Version: before.Version}, 400, "config.base_url")
	after, err := accounts.GetByID(ctx, rocket)
	require.NoError(t, err)
	require.Equal(t, before, after)
	request(http.MethodPut, accountPath+"/"+rocket.String(), automations.UpdateAccountRequest{Name: "changed", Config: goodRocket.Config, Version: before.Version, IsActive: true}, 200, "")
	after, err = accounts.GetByID(ctx, rocket)
	require.NoError(t, err)
	require.Equal(t, "changed", after.Name)
	require.Equal(t, before.Version+1, after.Version)
	request(http.MethodPut, accountPath+"/"+rocket.String(), automations.UpdateAccountRequest{Name: "stale", Config: goodRocket.Config, Version: before.Version, IsActive: true}, 409, "")
	slack := createdID(request(http.MethodPost, accountPath, automations.CreateAccountRequest{Name: "Slack", AccountType: automations.AccountSlack, IsActive: true}, 201, ""))
	telegram := createdID(request(http.MethodPost, accountPath, automations.CreateAccountRequest{Name: "Telegram", AccountType: automations.AccountTelegram, IsActive: true}, 201, ""))
	deleted := createdID(request(http.MethodPost, accountPath, automations.CreateAccountRequest{Name: "Deleted", AccountType: automations.AccountSlack, IsActive: true}, 201, ""))
	request(http.MethodDelete, accountPath+"/"+deleted.String(), nil, 204, "")
	email := createdID(request(http.MethodPost, accountPath, automations.CreateAccountRequest{
		Name: "SMTP", AccountType: automations.AccountEmail, Config: map[string]any{"smtp_host": "smtp.example.com", "from": "a@x.com", "smtp_port": 465}, IsActive: true,
	}, 201, ""))
	webhook := createdID(request(http.MethodPost, accountPath, automations.CreateAccountRequest{Name: "Webhook", AccountType: automations.AccountWebhook, IsActive: true}, 201, ""))
	request(http.MethodPost, channelPath, map[string]any{"name": "Slack", "accountId": slack, "isActive": true}, 400, "destination.channel_id")
	request(http.MethodPost, channelPath, map[string]any{"name": "Slack", "accountId": slack, "destination": nil, "isActive": true}, 400, "destination.channel_id")

	for _, tt := range []struct {
		account     id.ID
		destination map[string]any
		field       string
	}{
		{slack, map[string]any{"channel_id": "#general"}, "destination.channel_id"},
		{id.New(), map[string]any{"channel_id": "C123"}, "accountId"},
		{deleted, map[string]any{"channel_id": "C123"}, "accountId"},
	} {
		request(http.MethodPost, channelPath, automations.CreateChannelRequest{Name: "Bad", AccountID: tt.account, Destination: tt.destination, IsActive: true}, 400, tt.field)
	}
	stored, err := channels.List(ctx, nil)
	require.NoError(t, err)
	require.Empty(t, stored)
	slackDest := map[string]any{"channel_id": "C0123"}
	channel := createdID(request(http.MethodPost, channelPath, automations.CreateChannelRequest{Name: "Slack", AccountID: slack, Destination: slackDest, IsActive: true}, 201, ""))
	original, err := channels.GetByID(ctx, channel)
	require.NoError(t, err)
	for _, tt := range []struct {
		account id.ID
		field   string
	}{{rocket, "destination.room_id"}, {id.New(), "accountId"}, {deleted, "accountId"}} {
		request(http.MethodPut, channelPath+"/"+channel.String(), automations.UpdateChannelRequest{Name: "Bad transfer", AccountID: tt.account, Destination: slackDest, Version: original.Version}, 400, tt.field)
		current, err := channels.GetByID(ctx, channel)
		require.NoError(t, err)
		require.Equal(t, original, current)
	}
	request(http.MethodPut, channelPath+"/"+channel.String(), automations.UpdateChannelRequest{Name: "Rocket", AccountID: rocket, Destination: map[string]any{"room_id": "room"}, IsActive: true, Version: original.Version}, 200, "")
	current, err := channels.GetByID(ctx, channel)
	require.NoError(t, err)
	require.Equal(t, rocket, current.AccountID)
	require.Equal(t, original.Version+1, current.Version)
	tgChannel := createdID(request(http.MethodPost, channelPath, automations.CreateChannelRequest{Name: "Telegram", AccountID: telegram, Destination: map[string]any{"chat_id": int64(-1001234567890)}, IsActive: true}, 201, ""))
	tg, err := channels.GetByID(ctx, tgChannel)
	require.NoError(t, err)
	require.Equal(t, float64(-1001234567890), tg.Destination["chat_id"])

	for _, tt := range []struct {
		account     id.ID
		name        string
		destination map[string]any
	}{
		{email, "SMTP", map[string]any{"to": "a@x.com, b@x.com"}},
		{webhook, "Webhook", map[string]any{"url": "https://hook.example.com"}},
	} {
		key := createdID(request(http.MethodPost, channelPath, automations.CreateChannelRequest{Name: tt.name, AccountID: tt.account, Destination: tt.destination, IsActive: true}, 201, ""))
		saved, err := channels.GetByID(ctx, key)
		require.NoError(t, err)
		require.Equal(t, tt.destination, saved.Destination)
	}

	t.Run("channel write locks account until commit", func(t *testing.T) {
		require.NoError(t, db.Tx.RunInTransaction(ctx, func(txCtx context.Context) error {
			created, err := service.CreateChannel(txCtx, automations.CreateChannelRequest{Name: "Locked", AccountID: slack, Destination: slackDest, IsActive: true})
			require.NoError(t, err)
			// A separate connection cannot acquire the row lock required by soft deletion.
			var key id.ID
			err = db.Pool.QueryRow(ctx, "SELECT id FROM sys_automation_accounts WHERE id=$1 FOR UPDATE NOWAIT", slack).Scan(&key)
			var lockErr *pgconn.PgError
			require.ErrorAs(t, err, &lockErr)
			require.Equal(t, "55P03", lockErr.Code)
			_, err = service.UpdateChannel(txCtx, created.ID, automations.UpdateChannelRequest{Name: "Moved", AccountID: rocket, Destination: map[string]any{"room_id": "room"}, IsActive: true, Version: created.Version})
			require.NoError(t, err)
			err = db.Pool.QueryRow(ctx, "SELECT id FROM sys_automation_accounts WHERE id=$1 FOR UPDATE NOWAIT", rocket).Scan(&key)
			require.ErrorAs(t, err, &lockErr)
			require.Equal(t, "55P03", lockErr.Code)
			return nil
		}))
	})

	var meta struct {
		AccountTypes []struct {
			Value string `json:"value"`
		} `json:"accountTypes"`
	}
	require.NoError(t, json.Unmarshal(request(http.MethodGet, "/api/v1/system/automation-meta", nil, 200, "").Body.Bytes(), &meta))
	types := make([]string, 0, len(meta.AccountTypes))
	for _, item := range meta.AccountTypes {
		types = append(types, item.Value)
	}
	require.ElementsMatch(t, []string{"telegram", "email", "webhook", "slack", "rocketchat"}, types)
	request(http.MethodPost, accountPath+"/"+rocket.String()+"/test", nil, 404, "")
}
