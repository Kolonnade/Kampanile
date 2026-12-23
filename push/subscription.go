package push

import (
	"bytes"
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// Subscription is one browser that turned notifications on: the push
// service URL it gave and its encryption keys (base64url).
type Subscription struct {
	Endpoint string `json:"endpoint"`
	P256dh   string `json:"p256dh"`
	Auth     string `json:"auth"`
}

// Apple reports whether the subscription is Safari's (web.push.apple.com):
// push.apple.com or a host under it. Safari shows a notification for every
// push, so it never gets silent ones.
func (s Subscription) Apple() bool {
	u, err := url.Parse(s.Endpoint)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	return h == "push.apple.com" || strings.HasSuffix(h, ".push.apple.com")
}

// ErrBadSubscription: the endpoint or keys of a subscription are unusable.
var ErrBadSubscription = errors.New("push: bad subscription")

// DefaultHosts are the push services a subscription may point at: Google
// (Chrome and Chromium browsers: fcm.googleapis.com, and hosts such as
// jmt17.google.com), Mozilla, Apple and Microsoft (Edge). Pushes are POSTs
// from the server, so an arbitrary URL is not accepted.
var DefaultHosts = []string{"googleapis.com", "google.com", "push.services.mozilla.com", "push.apple.com", "notify.windows.com"}

// CheckEndpoint accepts an https URL on one of hosts (a host or a suffix of
// it), on the default port. Google has other services on its domains, some
// of which run anyone's code (script.google.com), so there only the paths of
// its push service are accepted.
func CheckEndpoint(endpoint string, hosts []string) error {
	if len(endpoint) > 2048 {
		return fmt.Errorf("%w: endpoint too long", ErrBadSubscription)
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Hostname() == "" {
		return fmt.Errorf("%w: endpoint must be an https URL of a push service", ErrBadSubscription)
	}
	h := strings.ToLower(u.Hostname())
	for _, ok := range hosts {
		ok = strings.ToLower(ok)
		if h == ok || strings.HasSuffix(h, "."+ok) {
			if onGoogle(h) && !googlePush(u) {
				return fmt.Errorf("%w: not a URL of Google's push service", ErrBadSubscription)
			}
			return nil
		}
	}
	return fmt.Errorf("%w: %s is not a known push service", ErrBadSubscription, h)
}

func onGoogle(host string) bool {
	for _, d := range []string{"google.com", "googleapis.com"} {
		if host == d || strings.HasSuffix(host, "."+d) {
			return true
		}
	}
	return false
}

// googlePush reports whether u has a path of FCM's web push endpoints, and
// no dot segment that would lead out of it.
func googlePush(u *url.URL) bool {
	if strings.Contains(u.Path, "..") {
		return false
	}
	return strings.HasPrefix(u.Path, "/fcm/send/") || strings.HasPrefix(u.Path, "/wp/")
}

// validKey reports whether p256dh is a point on P-256, uncompressed.
func validKey(p256dh string) bool {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(p256dh, "="))
	if err != nil {
		return false
	}
	_, err = ecdh.P256().NewPublicKey(b)
	return err == nil
}

// DecodeSubscription reads what the browser's PushSubscription.toJSON()
// gives ({endpoint, expirationTime, keys: {p256dh, auth}}; toJSON includes
// expirationTime, usually null) and checks it: the endpoint against hosts
// (nil is DefaultHosts), p256dh a point on P-256 and auth 16 bytes. Unknown
// fields are refused.
func DecodeSubscription(data []byte, hosts []string) (Subscription, error) {
	var in struct {
		Endpoint       string   `json:"endpoint"`
		ExpirationTime *float64 `json:"expirationTime"`
		Keys           struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		return Subscription{}, fmt.Errorf("%w: %v", ErrBadSubscription, err)
	}
	if hosts == nil {
		hosts = DefaultHosts
	}
	if err := CheckEndpoint(in.Endpoint, hosts); err != nil {
		return Subscription{}, err
	}
	b64 := func(s string) []byte {
		b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "="))
		if err != nil {
			return nil
		}
		return b
	}
	if !validKey(in.Keys.P256dh) {
		return Subscription{}, fmt.Errorf("%w: p256dh must be a 65-byte P-256 key", ErrBadSubscription)
	}
	if len(b64(in.Keys.Auth)) != 16 {
		return Subscription{}, fmt.Errorf("%w: auth must be 16 bytes", ErrBadSubscription)
	}
	return Subscription{Endpoint: in.Endpoint, P256dh: in.Keys.P256dh, Auth: in.Keys.Auth}, nil
}

// DeviceName names a browser from its User-Agent for a settings page:
// "Chrome on Mac", "Safari on iPhone". Unknown parts read "Browser" and
// "Unknown device".
func DeviceName(ua string) string {
	browser := "Browser"
	switch {
	case strings.Contains(ua, "Edg/") || strings.Contains(ua, "EdgA/") || strings.Contains(ua, "EdgiOS/"):
		browser = "Edge"
	case strings.Contains(ua, "Firefox/") || strings.Contains(ua, "FxiOS/"):
		browser = "Firefox"
	case strings.Contains(ua, "OPR/"):
		browser = "Opera"
	case strings.Contains(ua, "SamsungBrowser/"):
		browser = "Samsung Internet"
	case strings.Contains(ua, "Chrome/") || strings.Contains(ua, "CriOS/") || strings.Contains(ua, "Chromium/"):
		browser = "Chrome"
	case strings.Contains(ua, "Safari/") || strings.Contains(ua, "AppleWebKit/"):
		browser = "Safari"
	}
	device := ""
	switch {
	case strings.Contains(ua, "iPhone"):
		device = "iPhone"
	case strings.Contains(ua, "iPad"):
		device = "iPad"
	case strings.Contains(ua, "Android"):
		device = "Android"
	case strings.Contains(ua, "Macintosh") || strings.Contains(ua, "Mac OS X"):
		device = "Mac"
	case strings.Contains(ua, "Windows"):
		device = "Windows"
	case strings.Contains(ua, "CrOS"):
		device = "ChromeOS"
	case strings.Contains(ua, "Linux"):
		device = "Linux"
	}
	if device == "" {
		if browser == "Browser" {
			return "Unknown device"
		}
		return browser
	}
	return browser + " on " + device
}
