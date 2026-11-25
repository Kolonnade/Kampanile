package vapid_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/Kolonnade/Kampanile/vapid"
)

func gen(t *testing.T) vapid.Keys {
	t.Helper()
	k, err := vapid.Generate()
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestGenerate(t *testing.T) {
	k := gen(t)
	if err := vapid.Check(k.PublicKey, k.PrivateKey); err != nil {
		t.Fatal(err)
	}
	pub, err := base64.RawURLEncoding.DecodeString(k.PublicKey)
	if err != nil || len(pub) != 65 {
		t.Fatalf("public key %d bytes, %v", len(pub), err)
	}
}

func TestCheck(t *testing.T) {
	a, b := gen(t), gen(t)
	for name, c := range map[string][2]string{
		"mismatch": {a.PublicKey, b.PrivateKey.Reveal()},
		"garbage":  {"nope!", a.PrivateKey.Reveal()},
		"short":    {a.PublicKey[:20], a.PrivateKey.Reveal()},
		"priv":     {a.PublicKey, "abc"},
	} {
		if err := vapid.Check(c[0], vapid.PrivateKey(c[1])); !errors.Is(err, vapid.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestLoad(t *testing.T) {
	k := gen(t)
	other := gen(t)
	got, err := vapid.Load(env(nil))
	if err != nil || got.On() {
		t.Fatalf("none: %+v %v", got, err)
	}
	all := map[string]string{vapid.EnvPublicKey: k.PublicKey, vapid.EnvPrivateKey: k.PrivateKey.Reveal(), vapid.EnvSubject: "mailto:ops@example.com"}
	got, err = vapid.Load(env(all))
	if err != nil || !got.On() || got.PublicKey != k.PublicKey || got.Subject != "mailto:ops@example.com" {
		t.Fatalf("all: %+v %v", got, err)
	}
	for name, e := range map[string]map[string]string{
		"partial":  {vapid.EnvPublicKey: k.PublicKey},
		"mismatch": {vapid.EnvPublicKey: k.PublicKey, vapid.EnvPrivateKey: other.PrivateKey.Reveal(), vapid.EnvSubject: "mailto:ops@example.com"},
		"garbage":  {vapid.EnvPublicKey: "nope", vapid.EnvPrivateKey: k.PrivateKey.Reveal(), vapid.EnvSubject: "mailto:ops@example.com"},
		"subject":  {vapid.EnvPublicKey: k.PublicKey, vapid.EnvPrivateKey: k.PrivateKey.Reveal(), vapid.EnvSubject: "ops@example.com"},
		"http":     {vapid.EnvPublicKey: k.PublicKey, vapid.EnvPrivateKey: k.PrivateKey.Reveal(), vapid.EnvSubject: "http://example.com"},
	} {
		_, err := vapid.Load(env(e))
		if err == nil {
			t.Errorf("%s: accepted", name)
			continue
		}
		if name == "partial" {
			for _, v := range []string{vapid.EnvPublicKey, vapid.EnvPrivateKey, vapid.EnvSubject} {
				if !strings.Contains(err.Error(), v) {
					t.Errorf("partial: %v does not name %s", err, v)
				}
			}
		}
	}
}

func TestPrivateKeyRedacted(t *testing.T) {
	k := gen(t)
	k.Subject = "mailto:ops@example.com"
	secret := k.PrivateKey.Reveal()
	var outs []string
	for _, f := range []string{"%v", "%+v", "%#v", "%s"} {
		outs = append(outs, fmt.Sprintf(f, k), fmt.Sprintf(f, k.PrivateKey))
	}
	j, err := json.Marshal(k)
	if err != nil {
		t.Fatal(err)
	}
	outs = append(outs, string(j))
	var buf bytes.Buffer
	slog.New(slog.NewTextHandler(&buf, nil)).Info("keys", "keys", k, "priv", k.PrivateKey)
	outs = append(outs, buf.String())
	for _, o := range outs {
		if strings.Contains(o, secret) {
			t.Errorf("secret leaked: %s", o)
		}
	}
	if k.PrivateKey.Reveal() != secret || secret == "" {
		t.Fatal("Reveal")
	}
}

func TestSubscriber(t *testing.T) {
	if got := (vapid.Keys{Subject: "mailto:ops@example.com"}).Subscriber(); got != "ops@example.com" {
		t.Errorf("mailto: %q", got)
	}
	if got := (vapid.Keys{Subject: "https://example.com/contact"}).Subscriber(); got != "https://example.com/contact" {
		t.Errorf("https: %q", got)
	}
}

func TestEnv(t *testing.T) {
	k := gen(t)
	s := k.Env()
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("lines: %q", s)
	}
	m := map[string]string{}
	for _, l := range lines {
		name, v, _ := strings.Cut(l, "=")
		m[name] = v
	}
	got, err := vapid.Load(env(m))
	if err != nil || got.PublicKey != k.PublicKey || got.PrivateKey.Reveal() != k.PrivateKey.Reveal() || got.Subject != "mailto:you@example.com" {
		t.Fatalf("round trip: %+v %v", got, err)
	}
}
