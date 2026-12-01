// Package notify mengirim notifikasi ke pemilik (Telegram). Tanpa konfigurasi, pesan hanya dicatat di log.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"
)

type Notifier interface {
	Send(ctx context.Context, text string) error
}

type Telegram struct {
	Token, ChatID string
	HTTP          *http.Client
	BaseURL       string
}

func New(token, chatID string) Notifier {
	if token == "" || chatID == "" {
		return LogOnly{}
	}
	return &Telegram{Token: token, ChatID: chatID, HTTP: &http.Client{Timeout: 10 * time.Second}, BaseURL: "https://api.telegram.org"}
}

func (t *Telegram) Send(ctx context.Context, text string) error {
	if len(text) > 3900 {
		text = text[:3900] + "…"
	}
	body, _ := json.Marshal(map[string]any{"chat_id": t.ChatID, "text": text, "disable_web_page_preview": true})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/bot%s/sendMessage", t.BaseURL, t.Token), bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := t.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("telegram tidak terjangkau")
	}
	res.Body.Close()
	if res.StatusCode >= 300 {
		return fmt.Errorf("telegram menolak: HTTP %d", res.StatusCode)
	}
	return nil
}

type LogOnly struct{}

func (LogOnly) Send(_ context.Context, text string) error {
	slog.Info("[notifikasi]", "text", text)
	return nil
}
