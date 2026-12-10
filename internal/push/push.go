// Package push sends phone notifications through Expo's push service (which forwards to Google and Apple).
package push

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// Message is one notification to one phone.
type Message struct {
	To    string         `json:"to"`
	Title string         `json:"title"`
	Body  string         `json:"body"`
	Data  map[string]any `json:"data,omitempty"`
	Sound string         `json:"sound,omitempty"`
}

// Sender delivers notifications and reports tokens that no longer work (app removed), so they can be deleted.
type Sender interface {
	Send(ctx context.Context, msgs []Message) (dead []string, err error)
}

// IsExpoToken reports whether s looks like an Expo push token.
func IsExpoToken(s string) bool {
	return (strings.HasPrefix(s, "ExponentPushToken[") || strings.HasPrefix(s, "ExpoPushToken[")) && strings.HasSuffix(s, "]") && len(s) < 200
}

// Expo talks to https://exp.host. accessToken is optional (only needed if push security is turned on in Expo).
type Expo struct {
	URL         string
	AccessToken string
	HTTP        *http.Client
}

func NewExpo(accessToken string) *Expo {
	return &Expo{URL: "https://exp.host/--/api/v2/push/send", AccessToken: accessToken, HTTP: &http.Client{Timeout: 15 * time.Second}}
}

func (e *Expo) Send(ctx context.Context, msgs []Message) ([]string, error) {
	var dead []string
	for start := 0; start < len(msgs); start += 100 { // Expo takes at most 100 per request
		batch := msgs[start:min(start+100, len(msgs))]
		for i := range batch {
			if batch[i].Sound == "" {
				batch[i].Sound = "default"
			}
		}
		body, _ := json.Marshal(batch)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.URL, bytes.NewReader(body))
		if err != nil {
			return dead, err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json")
		if e.AccessToken != "" {
			req.Header.Set("Authorization", "Bearer "+e.AccessToken)
		}
		res, err := e.HTTP.Do(req)
		if err != nil {
			return dead, err
		}
		var out struct {
			Data []struct {
				Status  string `json:"status"`
				Details struct {
					Error string `json:"error"`
				} `json:"details"`
			} `json:"data"`
		}
		err = json.NewDecoder(res.Body).Decode(&out)
		res.Body.Close()
		if res.StatusCode >= 300 {
			return dead, fmt.Errorf("expo push: status %d", res.StatusCode)
		}
		if err != nil {
			return dead, err
		}
		for i, t := range out.Data {
			if i < len(batch) && t.Status == "error" && t.Details.Error == "DeviceNotRegistered" {
				dead = append(dead, batch[i].To)
			}
		}
	}
	return dead, nil
}
