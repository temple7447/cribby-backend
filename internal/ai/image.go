package ai

import (
	"bytes"
	"context"
	"encoding/base64"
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

// ImageClient draws pictures through Eden AI (https://www.edenai.co), one key for many image models.
// Server-side only: the key never reaches a browser.
type ImageClient struct {
	APIKey string
	Model  string // an Eden model id, e.g. image/generation/ovhcloud/stable-diffusion-xl-base-v10
	URL    string // overridable for tests
	HTTP   *http.Client
}

func NewImages(apiKey, model string) *ImageClient {
	return &ImageClient{
		APIKey: apiKey, Model: model,
		URL:  "https://api.edenai.run/v3/universal-ai/",
		HTTP: &http.Client{Timeout: 100 * time.Second},
	}
}

func (c *ImageClient) Configured() bool { return c != nil && c.APIKey != "" && c.Model != "" }

// Generate returns the bytes of one picture for the prompt.
func (c *ImageClient) Generate(ctx context.Context, prompt string) ([]byte, error) {
	if !c.Configured() {
		return nil, ErrNotConfigured
	}
	body, _ := json.Marshal(map[string]any{
		"model": c.Model, "input": map[string]any{"text": prompt}, "show_original_response": false,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 24<<20))
	if err != nil {
		return nil, err
	}
	var out struct {
		Status string `json:"status"`
		Output struct {
			Items []struct {
				Image string `json:"image"`
			} `json:"items"`
		} `json:"output"`
		Error json.RawMessage `json:"error"`
	}
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode >= 300 || (out.Status != "" && out.Status != "success") {
		return nil, &APIError{Status: resp.StatusCode, Message: truncateRunes(strings.TrimSpace(string(raw)), 300)}
	}
	if len(out.Output.Items) == 0 || out.Output.Items[0].Image == "" {
		return nil, errors.New("eden: no image in response")
	}
	img, err := base64.StdEncoding.DecodeString(out.Output.Items[0].Image)
	if err != nil || len(img) == 0 {
		return nil, fmt.Errorf("eden: image was not valid base64: %v", err)
	}
	return img, nil
}

// ImageProvider is one place pictures can be drawn.
type ImageProvider interface {
	Name() string
	Configured() bool
	Generate(ctx context.Context, prompt string) ([]byte, error)
}

func (c *ImageClient) Name() string { return "eden" }

// AIMLImageClient draws pictures through AIML API (https://aimlapi.com), an OpenAI-style image API.
type AIMLImageClient struct {
	APIKey string
	Model  string
	URL    string // overridable for tests
	HTTP   *http.Client
}

func NewAIMLImages(apiKey, model string) *AIMLImageClient {
	return &AIMLImageClient{
		APIKey: apiKey, Model: model,
		URL:  "https://api.aimlapi.com/v1/images/generations",
		HTTP: &http.Client{Timeout: 100 * time.Second},
	}
}

func (c *AIMLImageClient) Name() string     { return "aimlapi" }
func (c *AIMLImageClient) Configured() bool { return c != nil && c.APIKey != "" && c.Model != "" }

func (c *AIMLImageClient) Generate(ctx context.Context, prompt string) ([]byte, error) {
	if !c.Configured() {
		return nil, ErrNotConfigured
	}
	body, _ := json.Marshal(map[string]any{"model": c.Model, "prompt": prompt})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 24<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, &APIError{Status: resp.StatusCode, Message: truncateRunes(strings.TrimSpace(string(raw)), 300)}
	}
	// Models answer either {"data":[{"url"|"b64_json"}]} or {"images":[{"url"}]}.
	var out struct {
		Data []struct {
			URL     string `json:"url"`
			B64JSON string `json:"b64_json"`
		} `json:"data"`
		Images []struct {
			URL string `json:"url"`
		} `json:"images"`
	}
	_ = json.Unmarshal(raw, &out)
	var url, b64 string
	if len(out.Data) > 0 {
		url, b64 = out.Data[0].URL, out.Data[0].B64JSON
	} else if len(out.Images) > 0 {
		url = out.Images[0].URL
	}
	if b64 != "" {
		img, err := base64.StdEncoding.DecodeString(b64)
		if err != nil || len(img) == 0 {
			return nil, fmt.Errorf("aimlapi: image was not valid base64: %v", err)
		}
		return img, nil
	}
	if url == "" {
		return nil, errors.New("aimlapi: no image in response")
	}
	getReq, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	imgResp, err := c.HTTP.Do(getReq)
	if err != nil {
		return nil, err
	}
	defer imgResp.Body.Close()
	if imgResp.StatusCode >= 300 {
		return nil, &APIError{Status: imgResp.StatusCode, Message: "aimlapi: could not download the picture"}
	}
	img, err := io.ReadAll(io.LimitReader(imgResp.Body, 24<<20))
	if err != nil || len(img) == 0 {
		return nil, fmt.Errorf("aimlapi: empty picture download: %v", err)
	}
	return img, nil
}

// ImageSet draws with the first provider that works and moves on to the next when one fails, so one
// provider going down doesn't stop the pictures. A provider that just failed rests for a while.
type ImageSet struct {
	Providers []ImageProvider
	Log       *slog.Logger
	// AttemptTimeout bounds every provider except the last one tried.
	AttemptTimeout time.Duration

	mu    sync.Mutex
	until map[string]time.Time
}

func NewImageSet(providers ...ImageProvider) *ImageSet {
	return &ImageSet{Providers: providers, AttemptTimeout: 45 * time.Second, until: map[string]time.Time{}}
}

// Configured is true when at least one provider has a key.
func (s *ImageSet) Configured() bool {
	if s == nil {
		return false
	}
	for _, p := range s.Providers {
		if p != nil && p.Configured() {
			return true
		}
	}
	return false
}

func (s *ImageSet) order() []ImageProvider {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	var healthy, resting []ImageProvider
	for _, p := range s.Providers {
		if p == nil || !p.Configured() {
			continue
		}
		if s.until[p.Name()].After(now) {
			resting = append(resting, p)
		} else {
			healthy = append(healthy, p)
		}
	}
	return append(healthy, resting...)
}

func (s *ImageSet) Generate(ctx context.Context, prompt string) ([]byte, error) {
	order := s.order()
	if len(order) == 0 {
		return nil, ErrNotConfigured
	}
	var lastErr error
	for i, p := range order {
		attemptCtx, cancel := ctx, context.CancelFunc(func() {})
		if i < len(order)-1 && s.AttemptTimeout > 0 {
			attemptCtx, cancel = context.WithTimeout(ctx, s.AttemptTimeout)
		}
		img, err := p.Generate(attemptCtx, prompt)
		cancel()
		if err == nil {
			if i > 0 && s.Log != nil {
				s.Log.Warn("image backup provider drew the picture", "provider", p.Name())
			}
			return img, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return nil, err
		}
		rest := time.Minute
		var apiErr *APIError
		if errors.As(err, &apiErr) {
			switch apiErr.Status {
			case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden, http.StatusTooManyRequests:
				rest = 10 * time.Minute // no money, a bad key or a limit won't fix itself in a minute
			}
		}
		s.mu.Lock()
		s.until[p.Name()] = time.Now().Add(rest)
		s.mu.Unlock()
		if s.Log != nil {
			s.Log.Warn("image provider failed", "provider", p.Name(), "err", err)
		}
	}
	return nil, lastErr
}
