package mail

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

const maxAnswer = 64 << 10

var nightmailClient = &http.Client{
	// The key is for nobody else.
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// sendNightmail uses https://nightmail.dev/docs/operations/sendEmail.md.
func (s Settings) sendNightmail(ctx context.Context, m Message) error {
	fields := map[string]any{
		"from": s.From, "fromName": s.FromName, "to": m.To, "subject": m.Subject, "text": m.Text,
		"kind": "transactional", "autoSubmitted": "auto-generated",
		// It would lead the links through another server.
		"tracking": false,
	}
	if m.HTML != "" {
		fields["html"] = m.HTML
	}

	body, err := json.Marshal(fields)
	if err != nil {
		return fmt.Errorf("encode mail; %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.URL+"/v1/emails/send", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("ask Nightmail; %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+s.Key)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", m.id)

	resp, err := nightmailClient.Do(req)
	if err != nil {
		return temporary{fmt.Errorf("ask Nightmail; %w", err)}
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode/100 == 2 {
		return nil
	}

	var answer struct {
		Error struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			Retryable bool   `json:"retryable"`
		} `json:"error"`
	}
	_ = json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(&answer)

	err = fmt.Errorf("Nightmail answered with %d %s: %s", resp.StatusCode, answer.Error.Code, answer.Error.Message)
	if answer.Error.Retryable || resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return temporary{err}
	}

	return err
}
