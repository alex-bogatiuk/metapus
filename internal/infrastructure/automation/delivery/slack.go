package delivery

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/application/automation"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
	"github.com/alex-bogatiuk/metapus/internal/infrastructure/urlsafe"
)

// SlackAdapter delivers messages and files via the Slack Web API.
type SlackAdapter struct {
	baseURL       string
	client        *http.Client
	resolveURL    urlResolver
	clientFactory pinnedClientFactory
	newBudget     func() *retryBudget
}

func NewSlackAdapter() *SlackAdapter {
	return &SlackAdapter{
		baseURL:       "https://slack.com/api",
		client:        &http.Client{Timeout: _messageTimeout, CheckRedirect: rejectRedirect},
		resolveURL:    urlsafe.ResolvePublicURLContext,
		clientFactory: newPinnedAutomationWebhookClient,
		newBudget:     newRetryBudget,
	}
}

var _slackEscape = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

type slackResponse struct {
	OK        bool   `json:"ok"`
	Error     string `json:"error"`
	UploadURL string `json:"upload_url"`
	FileID    string `json:"file_id"`
}

func (a *SlackAdapter) Deliver(ctx context.Context, destination, _ map[string]any, credentials []byte, message automation.Message, attachments []automation.Attachment) error {
	channel, _ := destination["channel_id"].(string)
	token := string(credentials)
	if channel == "" || token == "" {
		return fmt.Errorf("slack channel ID and bot token are required")
	}
	budget := a.newBudget()
	text := _slackEscape.Replace(message.Text)
	if len(attachments) == 0 {
		_, err := a.call(ctx, budget, token, "chat.postMessage", map[string]string{"channel": channel, "text": text})
		return err
	}

	files := make([]map[string]string, 0, len(attachments))
	for _, attachment := range attachments {
		fileID, err := a.upload(ctx, budget, token, attachment)
		if err != nil {
			return err
		}
		files = append(files, map[string]string{"id": fileID, "title": attachment.FileName})
	}
	_, err := a.call(ctx, budget, token, "files.completeUploadExternal", map[string]any{
		"files": files, "channel_id": channel, "initial_comment": text,
	})
	return err
}

func (a *SlackAdapter) call(ctx context.Context, budget *retryBudget, token, method string, value any) (slackResponse, error) {
	headers := jsonHeaders()
	headers.Set("Authorization", "Bearer "+token)
	var result httpResponse
	var err error
	if form, ok := value.(url.Values); ok {
		headers.Set("Content-Type", "application/x-www-form-urlencoded")
		result, err = budget.post(ctx, a.client, "slack", a.baseURL+"/"+method, headers, []byte(form.Encode()))
	} else {
		result, err = postJSON(ctx, budget, a.client, "slack", a.baseURL+"/"+method, headers, value)
	}
	if err != nil {
		return slackResponse{}, fmt.Errorf("slack %s: %w", method, err)
	}
	var response slackResponse
	if !successful(result.status) {
		return response, fmt.Errorf("slack %s: HTTP %d", method, result.status)
	}
	if err := json.Unmarshal(result.body, &response); err != nil {
		return response, fmt.Errorf("slack %s: invalid JSON response", method)
	}
	if !response.OK {
		return response, fmt.Errorf("slack %s: %s", method, responseText(response.Error, token, 300))
	}
	return response, nil
}

func (a *SlackAdapter) upload(ctx context.Context, budget *retryBudget, token string, attachment automation.Attachment) (string, error) {
	response, err := a.call(ctx, budget, token, "files.getUploadURLExternal", url.Values{
		"filename": {attachment.FileName}, "length": {strconv.Itoa(len(attachment.Data))},
	})
	if err != nil {
		return "", err
	}
	if response.FileID == "" || response.UploadURL == "" {
		return "", fmt.Errorf("slack files.getUploadURLExternal: missing upload URL or file ID")
	}
	resolved, err := a.resolveURL(ctx, response.UploadURL, "upload_url")
	if err != nil {
		return "", fmt.Errorf("slack upload URL rejected")
	}
	client := a.clientFactory(resolved, _fileTimeout)
	defer client.CloseIdleConnections()
	result, err := budget.post(ctx, client, "slack", resolved.Parsed.String(), http.Header{"Content-Type": {"application/octet-stream"}}, attachment.Data)
	if err != nil {
		return "", fmt.Errorf("slack file upload: %w", err)
	}
	if result.status != http.StatusOK {
		return "", fmt.Errorf("slack file upload: HTTP %d", result.status)
	}
	return response.FileID, nil
}
