// Package ai is a minimal OpenRouter client (https://openrouter.ai), used by the
// Cribby AI concierge. The API key lives only on the server.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
)

// APIError is an error response from OpenRouter (or the model provider behind it).
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("openrouter %d: %.300s", e.Status, e.Message) }

// ErrNotConfigured is returned when no API key is set.
var ErrNotConfigured = errors.New("ai assistant is not configured")

type Message struct {
	Role    string `json:"role"` // system | user | assistant
	Content string `json:"content"`
}

type Client struct {
	APIKey    string
	Model     string
	Fallbacks []string // tried in order when Model (or an earlier fallback) fails
	Reasoning bool     // ask the model to think before answering (slower, usually better)
	URL       string   // overridable for tests
	HTTP      *http.Client
	MaxTokens int
	Log       *slog.Logger // optional: says when a backup model had to answer

	// AttemptTimeout bounds each model except the last one tried, so a hung model can't eat the whole wait.
	AttemptTimeout time.Duration
	// TotalTimeout bounds the whole Chat call across every model. Hosting proxies drop requests that run
	// past about 100 seconds, and the browser then sees no answer at all, so stay well under that.
	TotalTimeout time.Duration
	// HedgeAfter starts the next model alongside one that hasn't answered yet; 0 turns that off.
	HedgeAfter time.Duration

	routes map[string]route // backup models served by another provider, by the name they go by in Fallbacks

	mu    sync.Mutex
	until map[string]time.Time // model -> don't try it first until then (it just failed)
}

func New(apiKey, model string, reasoning bool) *Client {
	return &Client{
		APIKey: apiKey, Model: model, Reasoning: reasoning,
		URL:       "https://openrouter.ai/api/v1/chat/completions",
		HTTP:      &http.Client{Timeout: 90 * time.Second},
		MaxTokens: 6000, // thinking tokens count against this too; long JSON plans were being cut off at 1500

		// nemotron-3.5-super-vl needs 40-50s for the long advisor answers, so the first model gets 55s and a
		// backup still has room inside the total.
		AttemptTimeout: 55 * time.Second,
		TotalTimeout:   85 * time.Second,
		HedgeAfter:     25 * time.Second,
	}
}

// WithFallback adds a backup model, used only when the main one fails. Empty or repeated names are ignored.
func (c *Client) WithFallback(models ...string) *Client {
	for _, m := range models {
		m = strings.TrimSpace(m)
		if m == "" || m == c.Model {
			continue
		}
		dup := false
		for _, f := range c.Fallbacks {
			if f == m {
				dup = true
			}
		}
		if !dup {
			c.Fallbacks = append(c.Fallbacks, m)
		}
	}
	return c
}

// route is a model hosted somewhere other than OpenRouter (same chat format, own address and key).
type route struct{ url, key, model string }

// WithExtraProvider adds a last-resort model from another OpenAI-style provider, tried after the OpenRouter
// models. name only labels it in logs; it is skipped when the key or address is empty.
func (c *Client) WithExtraProvider(name, url, key, model string) *Client {
	if name == "" || url == "" || key == "" || model == "" {
		return c
	}
	if c.routes == nil {
		c.routes = map[string]route{}
	}
	c.routes[name] = route{url, key, model}
	c.Fallbacks = append(c.Fallbacks, name)
	return c
}

func (c *Client) Configured() bool { return c != nil && c.APIKey != "" && c.Model != "" }

// Chat sends the conversation and returns the assistant's reply text. Any
// "reasoning" the model returns is deliberately discarded — users only see the answer.
//
// With backup models set, a failure (error, rate limit, timeout, empty answer) moves on to the next model,
// so one model going down or hitting its limit doesn't take the assistant with it. A model that just failed
// is tried last for a while, so people aren't kept waiting on it every time.
func (c *Client) Chat(ctx context.Context, msgs []Message) (string, error) {
	return c.ChatWithin(ctx, msgs, c.TotalTimeout)
}

// ChatWithin is Chat with its own overall time limit, for background work that has no proxy waiting on it.
func (c *Client) ChatWithin(ctx context.Context, msgs []Message, total time.Duration) (string, error) {
	if !c.Configured() {
		return "", ErrNotConfigured
	}
	if total > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, total)
		defer cancel()
	}
	order := c.order()
	var lastErr error
	allBadRequest := true

	// Models run one after another, but when the current one is slow (HedgeAfter) the next one starts
	// alongside it and the first good answer wins. A slow free model then no longer eats the whole wait.
	type result struct {
		idx   int
		reply string
		err   error
	}
	results := make(chan result, len(order))
	var cancels []context.CancelFunc
	defer func() {
		for _, cancel := range cancels {
			cancel()
		}
	}()
	launch := func(i int) {
		attemptCtx, cancel := ctx, context.CancelFunc(func() {})
		if i < len(order)-1 && c.AttemptTimeout > 0 {
			attemptCtx, cancel = context.WithTimeout(ctx, c.AttemptTimeout)
		}
		cancels = append(cancels, cancel)
		go func() {
			reply, err := c.chatOnce(attemptCtx, order[i], msgs)
			results <- result{i, reply, err}
		}()
	}
	next, running := 1, 1
	launch(0)
	for running > 0 {
		var hedge <-chan time.Time
		if c.HedgeAfter > 0 && next < len(order) {
			hedge = time.After(c.HedgeAfter)
		}
		select {
		case <-hedge:
			if c.Log != nil {
				c.Log.Warn("ai model is slow, asking the next one too", "model", order[next-1], "next", order[next])
			}
			launch(next)
			next++
			running++
		case r := <-results:
			running--
			if r.err == nil {
				if r.idx > 0 && c.Log != nil {
					c.Log.Warn("ai backup model answered", "model", order[r.idx], "after", order[:r.idx])
				}
				return r.reply, nil
			}
			lastErr = r.err
			if ctx.Err() != nil { // the caller gave up or ran out of time: more attempts can't help
				return "", r.err
			}
			var apiErr *APIError
			if !(errors.As(r.err, &apiErr) && apiErr.Status == http.StatusBadRequest) {
				allBadRequest = false
			}
			c.markFailed(order[r.idx], r.err)
			if c.Log != nil && next < len(order) {
				c.Log.Warn("ai model failed, trying the next one", "model", order[r.idx], "err", r.err)
			}
			if next < len(order) {
				launch(next)
				next++
				running++
			}
		}
	}
	// If every model refused the text itself (HTTP 400), keep that signal: the caller treats it specially.
	var apiErr *APIError
	if allBadRequest && errors.As(lastErr, &apiErr) {
		return "", apiErr
	}
	return "", lastErr
}

// order is the models to try: the healthy ones in their set order, then any that failed recently.
func (c *Client) order() []string {
	all := append([]string{c.Model}, c.Fallbacks...)
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	var healthy, resting []string
	for _, m := range all {
		if t, ok := c.until[m]; ok && now.Before(t) {
			resting = append(resting, m)
		} else {
			healthy = append(healthy, m)
		}
	}
	return append(healthy, resting...)
}

// markFailed benches a model for a while. A refusal of the text itself (400) says nothing about the model.
func (c *Client) markFailed(model string, err error) {
	if errors.Is(err, context.DeadlineExceeded) {
		return // just slow: the next model is already started alongside it, and the best model should stay first
	}
	rest := time.Minute
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		switch apiErr.Status {
		case http.StatusBadRequest:
			return
		case http.StatusTooManyRequests, http.StatusPaymentRequired, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusGone:
			rest = 10 * time.Minute // a limit, a bad key or a retired model won't fix itself in a minute
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.until == nil {
		c.until = map[string]time.Time{}
	}
	c.until[model] = time.Now().Add(rest)
}

// chatOnce asks one model.
func (c *Client) chatOnce(ctx context.Context, model string, msgs []Message) (string, error) {
	url, key, wire := c.URL, c.APIKey, model
	other, elsewhere := c.routes[model]
	if elsewhere {
		url, key, wire = other.url, other.key, other.model
	}
	body := map[string]any{
		"model": wire, "messages": msgs, "max_tokens": c.MaxTokens, "temperature": 0.4,
	}
	if c.Reasoning && !elsewhere {
		// Short thinking keeps answers fast and leaves the token budget for the answer itself;
		// exclude keeps the thinking out of the response, since it is thrown away anyway.
		body["reasoning"] = map[string]any{"effort": "low", "exclude": true}
	}
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	// Optional attribution headers OpenRouter uses for app rankings.
	req.Header.Set("HTTP-Referer", "https://cribby.space")
	req.Header.Set("X-Title", "Cribby")

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if readErr != nil {
		return "", readErr // usually the attempt's timeout hit while the reply was still coming
	}

	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode >= 300 || out.Error != nil {
		msg := strings.TrimSpace(string(raw))
		if out.Error != nil && out.Error.Message != "" {
			msg = out.Error.Message
		}
		return "", &APIError{Status: resp.StatusCode, Message: msg}
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("openrouter: no choices in response (status %d, body %q)", resp.StatusCode, truncateRunes(strings.TrimSpace(string(raw)), 300))
	}
	reply := strings.TrimSpace(out.Choices[0].Message.Content)
	if reply == "" {
		return "", errors.New("openrouter: empty reply (model may have run out of tokens while reasoning)")
	}
	return reply, nil
}

// truncateRunes shortens s to at most n characters for log lines.
func truncateRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
