package poller

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/jooya98/tg-bot/backend/internal/telegram"
	"github.com/jooya98/tg-bot/backend/services"
)

type bot struct {
	key   string
	token string
}

type Pollers struct {
	cfg    *services.Services
	client *http.Client
}

func Start(ctx context.Context, cfg *services.Services) {
	p := &Pollers{
		cfg:    cfg,
		client: cfg.HTTPClient,
	}
	bots := []bot{
		{key: "requester", token: cfg.RequesterBotToken},
		{key: "delivery", token: cfg.DeliveryBotToken},
	}
	for _, current := range bots {
		if current.token == "" {
			continue
		}
		go p.run(ctx, current)
	}
}

func (p *Pollers) run(ctx context.Context, current bot) {
	offset, err := p.loadOffset(ctx, current.key)
	if err != nil {
		slog.Error("Telegram poller could not load its offset", "bot", current.key)
		offset = 0
	}

	for {
		if ctx.Err() != nil {
			return
		}
		updates, err := p.getUpdates(ctx, current, offset)
		if err != nil {
			slog.Warn("Telegram long poll failed", "bot", current.key)
			if !wait(ctx, p.cfg.PollRetry) {
				return
			}
			continue
		}
		for _, update := range updates {
			if ctx.Err() != nil {
				return
			}
			if err := p.forward(ctx, current.key, update); err != nil {
				slog.Warn("Telegram update forwarding failed", "bot", current.key)
				break
			}
			offset = update.UpdateID + 1
		}
	}
}

func (p *Pollers) loadOffset(ctx context.Context, botKey string) (int64, error) {
	endpoint := p.cfg.TelegramForwardURL + "/" + botKey + "/offset"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("X-TgBot-Internal-Token", p.cfg.InternalToken)
	resp, err := p.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	var envelope map[string]json.RawMessage
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64*1024)).Decode(&envelope); err != nil {
		return 0, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, errors.New("offset endpoint rejected the request")
	}
	var offset int64
	if err := json.Unmarshal(envelope["next_offset"], &offset); err != nil {
		return 0, err
	}
	return offset, nil
}

func (p *Pollers) getUpdates(ctx context.Context, current bot, offset int64) ([]telegram.Update, error) {
	values := url.Values{}
	values.Set("timeout", strconv.Itoa(int(p.cfg.PollTimeout.Seconds())))
	values.Set("offset", strconv.FormatInt(offset, 10))
	values.Set("allowed_updates", "[\"message\"]")
	endpoint := p.cfg.TelegramAPIBaseURL + "/bot" + current.token + "/getUpdates?" + values.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	timeout := p.cfg.PollTimeout + 15*time.Second
	client := *p.client
	client.Timeout = timeout
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var envelope map[string]json.RawMessage
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4*1024*1024)).Decode(&envelope); err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Telegram API returned HTTP %d", resp.StatusCode)
	}
	var ok bool
	if err := json.Unmarshal(envelope["ok"], &ok); err != nil || !ok {
		return nil, errors.New("Telegram getUpdates was rejected")
	}
	var updates []telegram.Update
	if err := json.Unmarshal(envelope["result"], &updates); err != nil {
		return nil, err
	}
	return updates, nil
}

func (p *Pollers) forward(ctx context.Context, botKey string, update telegram.Update) error {
	body, err := json.Marshal(update)
	if err != nil {
		return err
	}
	endpoint := p.cfg.TelegramForwardURL + "/" + botKey
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-TgBot-Internal-Token", p.cfg.InternalToken)
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64*1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return errors.New("internal update endpoint did not accept the update")
	}
	return nil
}

func wait(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
