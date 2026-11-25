// Package unsubscribe makes and checks stateless one-click unsubscribe
// tokens, and the List-Unsubscribe headers (RFC 2369, RFC 8058).
//
// A token names a subject (app-defined, such as "member/group") and a MAC
// over it for one scope (such as "email_digest"). It carries no sign-in
// power: it can only turn that one thing off. The one-click POST must work
// without cookies; a GET should show a confirmation, because link scanners
// open links.
//
// Compatibility: Token(Key(cookieKey, "agora/digest-unsubscribe"),
// "email_digest", memberID) is byte-identical to the tokens Agora already
// sent, so links in old emails keep working.
package unsubscribe

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strings"
)

const prefix = "e1."

// Key derives the key that signs tokens from a server secret and a label,
// so it survives restarts and differs per deployment and purpose.
func Key(secret []byte, label string) []byte {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte(label))
	return m.Sum(nil)
}

func validScope(scope string) bool { return scope != "" && !strings.Contains(scope, ":") }

func mac(key []byte, scope, subject string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("unsubscribe:" + scope + ":" + subject))
	return m.Sum(nil)[:20]
}

// Token is the unsubscribe token for subject in scope, or "" when key,
// scope or subject is empty or scope contains ':'.
func Token(key []byte, scope, subject string) string {
	if len(key) == 0 || !validScope(scope) || subject == "" {
		return ""
	}
	return prefix + base64.RawURLEncoding.EncodeToString([]byte(subject)) + "." +
		base64.RawURLEncoding.EncodeToString(mac(key, scope, subject))
}

// Verify returns the subject a token names, if its MAC is right for scope.
func Verify(key []byte, scope, token string) (subject string, ok bool) {
	if len(key) == 0 || !validScope(scope) || len(token) > 512 || !strings.HasPrefix(token, prefix) {
		return "", false
	}
	id64, mac64, found := strings.Cut(strings.TrimPrefix(token, prefix), ".")
	if !found {
		return "", false
	}
	id, err1 := base64.RawURLEncoding.DecodeString(id64)
	got, err2 := base64.RawURLEncoding.DecodeString(mac64)
	if err1 != nil || err2 != nil || len(id) == 0 {
		return "", false
	}
	if !hmac.Equal(got, mac(key, scope, string(id))) {
		return "", false
	}
	return string(id), true
}

// Headers are the email headers for a one-click unsubscribe link url.
func Headers(url string) map[string]string {
	return map[string]string{
		"List-Unsubscribe":      "<" + url + ">",
		"List-Unsubscribe-Post": "List-Unsubscribe=One-Click",
	}
}
