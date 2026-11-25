// Package vapid makes, loads and checks the VAPID key pair a server signs
// every Web Push with (RFC 8292).
//
// Never rotate the pair once people have subscribed: every browser
// subscription is bound to the public key it was made with, so a new pair
// makes every existing subscription silently stop receiving pushes.
//
// The subject is a contact for push services: mailto:you@example.com or an
// https URL. webpush-go adds "mailto:" to the subscriber itself, so pass
// Keys.Subscriber, not Subject, or the JWT says mailto:mailto:.
package vapid

import (
	"crypto/ecdh"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"

	webpush "github.com/SherClockHolmes/webpush-go"
)

// The environment variables Load reads.
const (
	EnvPublicKey  = "VAPID_PUBLIC_KEY"
	EnvPrivateKey = "VAPID_PRIVATE_KEY"
	EnvSubject    = "VAPID_SUBJECT"
)

// ErrInvalid: the keys are not a matching base64url P-256 pair.
var ErrInvalid = errors.New("vapid: invalid keys")

// PrivateKey is a base64url P-256 private key. It prints, marshals and
// logs as "[redacted]"; Reveal returns the key itself.
type PrivateKey string

const redacted = "[redacted]"

func (PrivateKey) String() string               { return redacted }
func (PrivateKey) GoString() string             { return redacted }
func (PrivateKey) MarshalText() ([]byte, error) { return []byte(redacted), nil }
func (PrivateKey) LogValue() slog.Value         { return slog.StringValue(redacted) }

// Reveal returns the key, for signing.
func (k PrivateKey) Reveal() string { return string(k) }

// Keys is a server's VAPID setup.
type Keys struct {
	PublicKey  string     // base64url P-256 public key (65 bytes)
	PrivateKey PrivateKey // base64url P-256 private key (32 bytes)
	Subject    string     // mailto:you@example.com or an https URL
}

// On reports whether Web Push is configured.
func (k Keys) On() bool { return k.PublicKey != "" }

// Subscriber is the subject as webpush-go wants it: without "mailto:",
// which the library adds itself (else the JWT says mailto:mailto:).
func (k Keys) Subscriber() string { return strings.TrimPrefix(k.Subject, "mailto:") }

// Env returns the keys as three NAME=value lines.
func (k Keys) Env() string {
	sub := k.Subject
	if sub == "" {
		sub = "mailto:you@example.com"
	}
	return EnvPublicKey + "=" + k.PublicKey + "\n" +
		EnvPrivateKey + "=" + k.PrivateKey.Reveal() + "\n" +
		EnvSubject + "=" + sub + "\n"
}

// Generate makes a new key pair. Subject is left empty.
func Generate() (Keys, error) {
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		return Keys{}, err
	}
	if err := Check(pub, PrivateKey(priv)); err != nil {
		return Keys{}, err
	}
	return Keys{PublicKey: pub, PrivateKey: PrivateKey(priv)}, nil
}

// Check checks that the keys are a matching P-256 pair in base64url.
// Errors wrap ErrInvalid.
func Check(public string, private PrivateKey) error {
	dec := func(s string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(strings.TrimRight(s, "=")) }
	pub, err := dec(public)
	if err != nil || len(pub) != 65 {
		return fmt.Errorf("%w: %s must be a base64url P-256 public key", ErrInvalid, EnvPublicKey)
	}
	priv, err := dec(private.Reveal())
	if err != nil || len(priv) != 32 {
		return fmt.Errorf("%w: %s must be a base64url P-256 private key", ErrInvalid, EnvPrivateKey)
	}
	k, err := ecdh.P256().NewPrivateKey(priv)
	if err != nil || string(k.PublicKey().Bytes()) != string(pub) {
		return fmt.Errorf("%w: %s and %s are not a pair", ErrInvalid, EnvPublicKey, EnvPrivateKey)
	}
	return nil
}

// CheckSubject accepts mailto:you@example.com or an https URL with a host,
// so push services can reach you.
func CheckSubject(s string) error {
	u, err := url.Parse(s)
	if err != nil || !(u.Scheme == "mailto" && u.Opaque != "" || u.Scheme == "https" && u.Host != "") {
		return fmt.Errorf("vapid: %s must be mailto:you@example.com or an https:// URL, so push services can reach you", EnvSubject)
	}
	return nil
}

// Load reads the three variables through getenv. None set is push off
// (Keys{}, nil); all three set are checked; some but not all is an error.
func Load(getenv func(string) string) (Keys, error) {
	k := Keys{
		PublicKey:  strings.TrimSpace(getenv(EnvPublicKey)),
		PrivateKey: PrivateKey(strings.TrimSpace(getenv(EnvPrivateKey))),
		Subject:    strings.TrimSpace(getenv(EnvSubject)),
	}
	set := 0
	for _, v := range []string{k.PublicKey, k.PrivateKey.Reveal(), k.Subject} {
		if v != "" {
			set++
		}
	}
	switch set {
	case 0:
		return Keys{}, nil
	case 3:
		if err := errors.Join(Check(k.PublicKey, k.PrivateKey), CheckSubject(k.Subject)); err != nil {
			return Keys{}, err
		}
		return k, nil
	default:
		return Keys{}, fmt.Errorf("vapid: %s, %s and %s go together: set all three, or none to turn push off", EnvPublicKey, EnvPrivateKey, EnvSubject)
	}
}

// FromEnv is Load(os.Getenv).
func FromEnv() (Keys, error) { return Load(os.Getenv) }
