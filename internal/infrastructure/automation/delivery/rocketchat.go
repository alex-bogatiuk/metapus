package delivery

import (
	"bytes"
	"context"
	"fmt"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"

	"github.com/alex-bogatiuk/metapus/internal/application/automation"
	"github.com/alex-bogatiuk/metapus/internal/core/json"
)

// RocketChatAdapter delivers messages and files using Rocket.Chat REST API.
type RocketChatAdapter struct {
	resolveURL    urlResolver
	clientFactory pinnedClientFactory
	newBudget     func() *retryBudget
}

func NewRocketChatAdapter(internalHosts map[string]struct{}) *RocketChatAdapter {
	return &RocketChatAdapter{
		resolveURL:    automationResolver(internalHosts),
		clientFactory: newPinnedAutomationWebhookClient,
		newBudget:     newRetryBudget,
	}
}

type rocketChatResponse struct {
	Success   bool   `json:"success"`
	ErrorType string `json:"errorType"`
	Error     string `json:"error"`
	File      struct {
		ID string `json:"_id"`
	} `json:"file"`
}

func (a *RocketChatAdapter) Deliver(ctx context.Context, destination, accountConfig map[string]any, credentials []byte, message automation.Message, attachments []automation.Attachment) error {
	baseURL, _ := accountConfig["base_url"].(string)
	userID, _ := accountConfig["user_id"].(string)
	roomID, _ := destination["room_id"].(string)
	token := string(credentials)
	if baseURL == "" || userID == "" || roomID == "" || token == "" {
		return fmt.Errorf("rocketchat base URL, user ID, room ID and token are required")
	}
	resolved, err := a.resolveURL(ctx, baseURL, "base_url")
	if err != nil {
		return fmt.Errorf("rocketchat base URL validation: %w", err)
	}
	if resolved.Parsed.RawQuery != "" || resolved.Parsed.ForceQuery || strings.Contains(baseURL, "#") {
		return fmt.Errorf("rocketchat base URL must not contain a query or fragment")
	}
	baseURL = strings.TrimRight(resolved.Parsed.String(), "/") + "/api/v1/"
	headers := jsonHeaders()
	headers.Set("X-Auth-Token", token)
	headers.Set("X-User-Id", userID)
	budget := a.newBudget()
	client := a.clientFactory(resolved, _messageTimeout)
	defer client.CloseIdleConnections()
	if len(attachments) == 0 {
		result, err := postJSON(ctx, budget, client, "rocketchat", baseURL+"chat.postMessage", headers, map[string]string{"roomId": roomID, "text": message.Text})
		_, err = rocketResult("chat.postMessage", token, result, err)
		return err
	}

	fileClient := a.clientFactory(resolved, _fileTimeout)
	defer fileClient.CloseIdleConnections()
	room := url.PathEscape(roomID)
	files := make([]string, 0, len(attachments))
	for _, attachment := range attachments {
		fileID, err := uploadRocketFile(ctx, budget, fileClient, baseURL+"rooms.media/"+room, headers, token, attachment)
		if err != nil {
			return err
		}
		files = append(files, fileID)
	}
	for i, fileID := range files {
		body := map[string]string{}
		if i == 0 {
			body["msg"] = message.Text
		}
		result, err := postJSON(ctx, budget, client, "rocketchat", baseURL+"rooms.mediaConfirm/"+room+"/"+url.PathEscape(fileID), headers, body)
		if _, err := rocketResult("rooms.mediaConfirm", token, result, err); err != nil {
			return err
		}
	}
	return nil
}

func uploadRocketFile(ctx context.Context, budget *retryBudget, client *http.Client, address string, headers http.Header, token string, attachment automation.Attachment) (string, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	header := make(textproto.MIMEHeader)
	header.Set("Content-Disposition", mime.FormatMediaType("form-data", map[string]string{"name": "file", "filename": attachment.FileName}))
	contentType := sanitizeSMTPHeaderValue(attachment.MimeType)
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	header.Set("Content-Type", contentType)
	part, err := writer.CreatePart(header)
	if err != nil {
		return "", fmt.Errorf("create rocket chat file part: %w", err)
	}
	if _, err := part.Write(attachment.Data); err != nil {
		return "", fmt.Errorf("write rocket chat file part: %w", err)
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("close rocket chat file upload: %w", err)
	}
	headers = headers.Clone()
	headers.Set("Content-Type", writer.FormDataContentType())
	result, err := budget.post(ctx, client, "rocketchat", address, headers, body.Bytes())
	response, err := rocketResult("rooms.media", token, result, err)
	if err != nil {
		return "", err
	}
	if response.File.ID == "" {
		return "", fmt.Errorf("rocketchat rooms.media: missing file ID")
	}
	return response.File.ID, nil
}

func rocketResult(method, token string, result httpResponse, err error) (rocketChatResponse, error) {
	var response rocketChatResponse
	if err != nil {
		return response, fmt.Errorf("rocketchat %s: %w", method, err)
	}
	if err := json.Unmarshal(result.body, &response); err != nil {
		return response, fmt.Errorf("rocketchat %s: HTTP %d, invalid JSON response", method, result.status)
	}
	if !successful(result.status) || !response.Success {
		reason := response.ErrorType
		if reason == "" {
			reason = response.Error
		}
		return response, fmt.Errorf("rocketchat %s: HTTP %d: %s", method, result.status, responseText(reason, token, 300))
	}
	return response, nil
}
