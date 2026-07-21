package verification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

type WebhookSender struct {
	endpoint string
	bearer   string
	client   *http.Client
}

func NewWebhookSender(endpoint, bearer string, timeout time.Duration) (*WebhookSender, error) {
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		return nil, errors.New("verification webhook must be an HTTPS URL")
	}
	if bearer == "" {
		return nil, errors.New("verification webhook credential is required")
	}
	if timeout <= 0 {
		return nil, errors.New("verification webhook timeout must be positive")
	}
	return &WebhookSender{endpoint: endpoint, bearer: bearer, client: &http.Client{Timeout: timeout}}, nil
}
func (s *WebhookSender) Send(ctx context.Context, account string, purpose Purpose, code, eventID string) error {
	payload, err := json.Marshal(map[string]string{"account": account, "purpose": string(purpose), "code": code, "eventId": eventID})
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, s.endpoint, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+s.bearer)
	request.Header.Set("Content-Type", "application/json")
	response, err := s.client.Do(request)
	if err != nil {
		return fmt.Errorf("verification provider request: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("verification provider returned status %d", response.StatusCode)
	}
	return nil
}
