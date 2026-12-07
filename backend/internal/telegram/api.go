package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/jooya98/tg-bot/backend/services"
)

type apiEnvelope struct {
	OK          bool            `json:"ok"`
	Description string          `json:"description"`
	Result      json.RawMessage `json:"result"`
}

type TelegramAPIError struct {
	StatusCode int
	Definitive bool
}

func (e *TelegramAPIError) Error() string {
	if e.StatusCode > 0 {
		return fmt.Sprintf("Telegram API returned HTTP %d", e.StatusCode)
	}
	return "Telegram API rejected the request"
}

type messageResult struct {
	MessageID int64 `json:"message_id"`
	Audio     *struct {
		FileID       string `json:"file_id"`
		FileUniqueID string `json:"file_unique_id"`
	} `json:"audio"`
	Video *struct {
		FileID       string `json:"file_id"`
		FileUniqueID string `json:"file_unique_id"`
	} `json:"video"`
	Document *struct {
		FileID       string `json:"file_id"`
		FileUniqueID string `json:"file_unique_id"`
	} `json:"document"`
}

func callAPI(ctx context.Context, botKey, method string, payload any, result any) error {
	cfg := services.From(ctx)
	token := cfg.RequesterBotToken
	if botKey == "delivery" {
		token = cfg.DeliveryBotToken
	}
	if token == "" || cfg.TelegramAPIBaseURL == "" {
		return errors.New("telegram bot API is not configured")
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return errors.New("could not encode Telegram API request")
	}
	endpoint := cfg.TelegramAPIBaseURL + "/bot" + token + "/" + method
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("could not create Telegram API request")
	}
	req.Header.Set("Content-Type", "application/json")

	client := *cfg.HTTPClient
	if method == "sendAudio" || method == "sendVideo" || method == "sendDocument" {
		client.Timeout = cfg.TelegramSendTimeout
	}
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("Telegram API request failed")
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return errors.New("could not read Telegram API response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &TelegramAPIError{
			StatusCode: resp.StatusCode,
			Definitive: resp.StatusCode >= 400 && resp.StatusCode < 500,
		}
	}

	var envelope apiEnvelope
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return errors.New("Telegram API response was invalid")
	}
	if !envelope.OK {
		return &TelegramAPIError{StatusCode: resp.StatusCode, Definitive: true}
	}
	if result != nil && len(envelope.Result) > 0 {
		if err := json.Unmarshal(envelope.Result, result); err != nil {
			return errors.New("Telegram API response was invalid")
		}
	}
	return nil
}

func sendMessage(ctx context.Context, botKey string, chatID int64, text string) error {
	return callAPI(ctx, botKey, "sendMessage", map[string]any{
		"chat_id": chatID,
		"text":    text,
	}, nil)
}
