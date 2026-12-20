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
	e.aiml.status = 403
	e.expect(502, "POST", "/admin/ai/image", marketing, body)
}

func TestPictureDrawingCanBeSwitchedOff(t *testing.T) {
	e := newEnv(t)
	marketing, _ := e.staffAs("mkt@gmail.com", "marketing")
	e.eden.client.APIKey, e.aiml.client.APIKey = "", ""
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

// fakeAIML stands in for AIML API: it answers with a link to a picture it also serves.
type fakeAIML struct {
	srv    *httptest.Server
	client *ai.AIMLImageClient
	mu     sync.Mutex
	status int
	calls  int
	last   map[string]any
}

func newFakeAIML() *fakeAIML {
	f := &fakeAIML{status: 200}
	mux := http.NewServeMux()
	mux.HandleFunc("/img.png", func(w http.ResponseWriter, r *http.Request) { w.Write(onePixelPNG) })
	mux.HandleFunc("/v1/images/generations", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.calls++
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &f.last)
		if f.status != 200 {
			w.WriteHeader(f.status)
			fmt.Fprint(w, `{"error":{"message":"You've run out of funds"}}`)
			return
		}
		fmt.Fprintf(w, `{"data":[{"url":"http://%s/img.png"}]}`, r.Host)
	})
	f.srv = httptest.NewServer(mux)
	f.client = ai.NewAIMLImages("aiml-test-key", "flux/schnell")
	f.client.URL = f.srv.URL + "/v1/images/generations"
	return f
}

func TestBackupProviderDrawsWhenEdenFails(t *testing.T) {
	e := newEnv(t)
	marketing, _ := e.staffAs("mkt@gmail.com", "marketing")
	body := obj{"prompt": "A sunny street near a campus gate"}

	// Eden is down: AIML draws the picture and the person never notices.
	e.eden.fail = true
	res, err := e.raw("POST", "/admin/ai/image", marketing, body)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !bytes.Equal(got, onePixelPNG) || e.aiml.calls != 1 {
		t.Fatalf("backup: status %d len %d aiml calls %d", res.StatusCode, len(got), e.aiml.calls)
	}
	if e.aiml.last["model"] != "flux/schnell" || !strings.Contains(e.aiml.last["prompt"].(string), "no text") {
		t.Fatalf("aiml request: %v", e.aiml.last)
	}

	// Eden is resting after its failure, so the next picture goes straight to AIML.
	edenCalls := e.eden.calls
	res2, err := e.raw("POST", "/admin/ai/image", marketing, body)
	if err != nil || res2.StatusCode != 200 {
		t.Fatalf("second picture: %v", err)
	}
	res2.Body.Close()
	if e.eden.calls != edenCalls {
		t.Fatalf("a provider that just failed should rest, but Eden was called again")
	}

	// Both providers down: one clear 502.
	e2 := newEnv(t)
	m2, _ := e2.staffAs("mkt@gmail.com", "marketing")
	e2.eden.fail = true
	e2.aiml.status = 403
	e2.expect(502, "POST", "/admin/ai/image", m2, body)
}
