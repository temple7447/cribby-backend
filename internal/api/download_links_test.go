package api

import (
	"strings"
	"testing"
)

func TestPostsEndWithDownloadLinks(t *testing.T) {
	got := withDownloadLinks(socialPost{Platform: "whatsapp", Text: "Find a home 🏠"})
	for _, want := range []string{"apps.apple.com/app/id6805274354", "play.google.com/store/apps/details?id=app.cribby.cribby", "www.cribby.space"} {
		if !strings.Contains(got.Text, want) {
			t.Fatalf("missing %s in %q", want, got.Text)
		}
	}
	if again := withDownloadLinks(got); again.Text != got.Text {
		t.Fatalf("links added twice: %q", again.Text)
	}
	if tt := withDownloadLinks(socialPost{Platform: "tiktok", Text: "script"}); tt.Text != "script" {
		t.Fatalf("tiktok script changed: %q", tt.Text)
	}
}
