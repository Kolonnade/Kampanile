package unsubscribe_test

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/Kolonnade/Kampanile/unsubscribe"
)

const scope = "email_digest"

func TestToken(t *testing.T) {
	key := unsubscribe.Key([]byte("k1"), "test")
	id := "0b6f7c1e-2a44-4d1e-9a51-6c1d2f3e4a5b"
	tok := unsubscribe.Token(key, scope, id)
	if got, ok := unsubscribe.Verify(key, scope, tok); !ok || got != id {
		t.Fatalf("valid token: %q %v", got, ok)
	}
	other := unsubscribe.Token(key, scope, "9c1d2f3e-4a5b-4d1e-9a51-0b6f7c1e2a44")
	for name, bad := range map[string]string{
		"other key":          unsubscribe.Token(unsubscribe.Key([]byte("k2"), "test"), scope, id),
		"tampered id":        tok[:len("e1.")] + other[len("e1."):strings.LastIndex(other, ".")] + tok[strings.LastIndex(tok, "."):],
		"tampered mac":       tok[:len(tok)-2] + flip(tok[len(tok)-2:]),
		"truncated":          tok[:len(tok)-5],
		"no mac":             tok[:strings.LastIndex(tok, ".")],
		"wrong version":      "e2" + tok[2:],
		"empty":              "",
		"garbage":            "e1.!!!.???",
		"mac from other one": tok[:strings.LastIndex(tok, ".")] + other[strings.LastIndex(other, "."):],
	} {
		if got, ok := unsubscribe.Verify(key, scope, bad); ok {
			t.Errorf("%s: accepted, subject %q", name, got)
		}
	}
	if _, ok := unsubscribe.Verify(nil, scope, tok); ok {
		t.Error("no key accepted a token")
	}
}

func flip(s string) string {
	if s[0] == 'A' {
		return "B" + s[1:]
	}
	return "A" + s[1:]
}

// Agora's original token code, copied here only to prove compatibility.
func agoraKey(cookieKey []byte) []byte {
	m := hmac.New(sha256.New, cookieKey)
	m.Write([]byte("agora/digest-unsubscribe"))
	return m.Sum(nil)
}

func agoraToken(key []byte, memberID string) string {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("unsubscribe:email_digest:" + memberID))
	return "e1." + base64.RawURLEncoding.EncodeToString([]byte(memberID)) + "." +
		base64.RawURLEncoding.EncodeToString(m.Sum(nil)[:20])
}

func TestAgoraCompatible(t *testing.T) {
	cookie := []byte("a cookie key")
	id := "0b6f7c1e-2a44-4d1e-9a51-6c1d2f3e4a5b"
	key := unsubscribe.Key(cookie, "agora/digest-unsubscribe")
	if string(key) != string(agoraKey(cookie)) {
		t.Fatal("keys differ")
	}
	old := agoraToken(agoraKey(cookie), id)
	if got := unsubscribe.Token(key, "email_digest", id); got != old {
		t.Fatalf("token %q, Agora %q", got, old)
	}
	if got, ok := unsubscribe.Verify(key, "email_digest", old); !ok || got != id {
		t.Fatalf("Agora token: %q %v", got, ok)
	}
}

func TestScope(t *testing.T) {
	key := unsubscribe.Key([]byte("k"), "test")
	tok := unsubscribe.Token(key, scope, "m1/g1")
	if got, ok := unsubscribe.Verify(key, scope, tok); !ok || got != "m1/g1" {
		t.Fatalf("round trip: %q %v", got, ok)
	}
	if _, ok := unsubscribe.Verify(key, "push", tok); ok {
		t.Error("other scope accepted")
	}
	for name, c := range map[string][2]string{"colon": {"a:b", "m1"}, "empty scope": {"", "m1"}, "empty subject": {scope, ""}} {
		if got := unsubscribe.Token(key, c[0], c[1]); got != "" {
			t.Errorf("%s: token %q", name, got)
		}
	}
	if _, ok := unsubscribe.Verify(key, "a:b", tok); ok {
		t.Error("colon scope verified")
	}
	if _, ok := unsubscribe.Verify(key, "", tok); ok {
		t.Error("empty scope verified")
	}
}

func TestHeaders(t *testing.T) {
	h := unsubscribe.Headers("https://app.example/unsubscribe/x")
	if h["List-Unsubscribe"] != "<https://app.example/unsubscribe/x>" || h["List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" || len(h) != 2 {
		t.Fatalf("headers %v", h)
	}
}
