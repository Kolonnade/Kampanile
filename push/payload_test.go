package push_test

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/Kolonnade/Kampanile/push"
)

func TestBuildPayload(t *testing.T) {
	m := push.Message{Title: "Alex", Body: "hi", URL: "https://app.example/x", Tag: "unread-u1"}
	p := push.BuildPayload(m)
	if p.WebPush != 8030 || p.Notification.Navigate != m.URL || p.Notification.Data.URL != m.URL || p.Notification.Tag != m.Tag || p.Notification.Title != "Alex" {
		t.Fatalf("payload %+v", p)
	}
	j, _ := json.Marshal(p)
	if strings.Contains(string(j), "app_badge") {
		t.Fatalf("badge without one: %s", j)
	}
	m.Badge = 3
	j, _ = json.Marshal(push.BuildPayload(m))
	if !strings.Contains(string(j), `"app_badge":3`) {
		t.Fatalf("badge: %s", j)
	}
}

func TestPreview(t *testing.T) {
	if got := push.Preview("**bold**\n\n> quoted `code`\tand\u0007 more", 120); got != "bold > quoted code and more" {
		t.Fatalf("preview %q", got)
	}
	got := push.Preview(strings.Repeat("word ", 60), push.PreviewRunes)
	if utf8.RuneCountInString(got) > push.PreviewRunes+1 || !strings.HasSuffix(got, "…") {
		t.Fatalf("long: %q", got)
	}
}

func TestTag(t *testing.T) {
	if got := push.Tag("unread", "u1"); got != "unread-u1" {
		t.Fatalf("tag %q", got)
	}
}
