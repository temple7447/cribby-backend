package api_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"campus-backend/internal/ai"
)

// onePixelPNG is a real 1x1 PNG, so the content type is detected as an image.
var onePixelPNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==")

// fakeEden stands in for Eden AI: it records the request and returns a canned picture.
type fakeEden struct {
	srv    *httptest.Server
	client *ai.ImageClient
	mu     sync.Mutex
	fail   bool
	calls  int
	last   map[string]any
	auth   string
}

func newFakeEden() *fakeEden {
	f := &fakeEden{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls++
		f.auth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &f.last)
		if f.fail {
			w.WriteHeader(http.StatusBadGateway)
			fmt.Fprint(w, `{"status":"fail","error":{"message":"provider down"}}`)
			return
		}
		out, _ := json.Marshal(map[string]any{"status": "success", "output": map[string]any{"items": []any{
			map[string]any{"image": base64.StdEncoding.EncodeToString(onePixelPNG)}}}})
		w.Write(out)
	}))
	f.client = ai.NewImages("eden-test-key", "image/generation/test/model")
	f.client.URL = f.srv.URL
	return f
}

func TestAdminGeneratesAPicture(t *testing.T) {
	e := newEnv(t)
	marketing, _ := e.staffAs("mkt@gmail.com", "marketing")
	mod, _ := e.staffAs("mod@gmail.com", "moderator")
	student, _ := e.signup("student@gmail.com")
	body := obj{"prompt": "A desk with a laptop showing a red warning icon"}

	// Only marketing-side staff may spend the image credit.
	e.expect(403, "POST", "/admin/ai/image", mod, body)
	e.expect(403, "POST", "/admin/ai/image", student, body)
	e.expect(422, "POST", "/admin/ai/image", marketing, obj{"prompt": "x"})

	res, err := e.raw("POST", "/admin/ai/image", marketing, body)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	got, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/png" || !bytes.Equal(got, onePixelPNG) {
		t.Fatalf("status %d type %q len %d", res.StatusCode, res.Header.Get("Content-Type"), len(got))
	}
	// The key and the model go to Eden; the prompt carries the no-text instruction.
	if e.eden.auth != "Bearer eden-test-key" || e.eden.last["model"] != "image/generation/test/model" {
		t.Fatalf("eden request: %v %v", e.eden.auth, e.eden.last)
	}
	text := e.eden.last["input"].(map[string]any)["text"].(string)
	if !strings.HasPrefix(text, "A desk with a laptop") || !strings.Contains(text, "no text") {
		t.Fatalf("prompt: %q", text)
	}

	// A provider failure is a clear 502, not a hang or a leak of the provider's text.
	e.eden.fail = true
	e.expect(502, "POST", "/admin/ai/image", marketing, body)
}

func TestPictureDrawingCanBeSwitchedOff(t *testing.T) {
	e := newEnv(t)
	marketing, _ := e.staffAs("mkt@gmail.com", "marketing")
	e.eden.client.APIKey = ""
	e.expect(503, "POST", "/admin/ai/image", marketing, obj{"prompt": "A sunny street near campus"})
}

// raw sends a JSON request and hands back the untouched response, for endpoints that answer with bytes.
func (e *env) raw(method, path, token string, body any) (*http.Response, error) {
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, e.srv.URL+"/api/v1"+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return http.DefaultClient.Do(req)
}
