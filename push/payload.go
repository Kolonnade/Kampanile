package push

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Message is what one notification says. The app decides all of it.
type Message struct {
	Title string
	Body  string
	URL   string // absolute URL the notification opens
	Tag   string // a newer push with the same tag replaces the shown one
	Lang  string
	Badge int // app badge count; 0 = no app badge
}

// Payload is a Declarative Web Push message. Safari shows it without
// running the service worker (Safari 18.4+ on iOS, 18.5+ on macOS; on iOS
// 16.4+ only for a web app added to the Home Screen). Other browsers hand
// the same JSON to the service worker, which shows payload.notification
// itself.
type Payload struct {
	WebPush      int          `json:"web_push"` // 8030 marks it declarative
	Notification Notification `json:"notification"`
	AppBadge     int          `json:"app_badge,omitempty"`
}

// Notification is the notification to show.
type Notification struct {
	Title    string           `json:"title"`
	Body     string           `json:"body,omitempty"`
	Navigate string           `json:"navigate"` // absolute URL; data.url for the service worker
	Tag      string           `json:"tag"`
	Lang     string           `json:"lang,omitempty"`
	Data     NotificationData `json:"data"`
}

// NotificationData travels with the notification to notificationclick.
type NotificationData struct {
	URL string `json:"url"`
}

// BuildPayload makes the declarative payload for m.
func BuildPayload(m Message) Payload {
	return Payload{
		WebPush: 8030,
		Notification: Notification{
			Title: m.Title, Body: m.Body, Navigate: m.URL, Tag: m.Tag, Lang: m.Lang,
			Data: NotificationData{URL: m.URL},
		},
		AppBadge: m.Badge,
	}
}

// Tag joins a kind and an id into a notification tag: "unread-u1".
func Tag(kind, id string) string { return kind + "-" + id }

// Preview flattens a message to one line of about n characters: Markdown
// markers and runs of white space are dropped, control characters removed.
func Preview(s string, n int) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			space = b.Len() > 0
			continue
		case unicode.IsControl(r), r == '*', r == '`', r == '#' && !space && b.Len() == 0, r == '>' && b.Len() == 0:
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	if utf8.RuneCountInString(out) <= n {
		return out
	}
	runes := []rune(out)
	cut := string(runes[:n])
	if i := strings.LastIndexByte(cut, ' '); i > n/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,.;:") + "…"
}
