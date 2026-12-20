package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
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
