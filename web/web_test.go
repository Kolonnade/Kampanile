package web_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kolonnade/Kampanile/web"
)

func get(t *testing.T, h http.Handler, method, path string, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, nil)
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func config(t *testing.T, body string) map[string]any {
	t.Helper()
	line, _, _ := strings.Cut(body, "\n")
	line = strings.TrimSuffix(strings.TrimPrefix(line, "self.kampanileConfig = "), ";")
	var m map[string]any
	if err := json.Unmarshal([]byte(line), &m); err != nil {
		t.Fatalf("prelude %q: %v", line, err)
	}
	return m
}

func swSource(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("sw.js")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestServiceWorker(t *testing.T) {
	h := web.Handler(web.Options{})
	w := get(t, h, "GET", web.ServiceWorkerPath, nil)
	if w.Code != 200 {
		t.Fatalf("status %d", w.Code)
	}
	for k, v := range map[string]string{"Content-Type": "text/javascript; charset=utf-8", "Cache-Control": "no-cache", "X-Content-Type-Options": "nosniff", "Service-Worker-Allowed": "/"} {
		if got := w.Header().Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	body := w.Body.String()
	if !strings.HasPrefix(body, "self.kampanileConfig = {") || !strings.Contains(body, swSource(t)) {
		t.Fatalf("body starts %q", body[:60])
	}
	c := config(t, body)
	if c["tag"] != "kampanile" || c["home"] != "/" || c["appBadge"] != false {
		t.Fatalf("defaults %v", c)
	}
	etag := w.Header().Get("ETag")
	if etag == "" {
		t.Fatal("no ETag")
	}
	if w := get(t, h, "GET", web.ServiceWorkerPath, map[string]string{"If-None-Match": etag}); w.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match: %d", w.Code)
	}
}

func TestHomeIsSameOrigin(t *testing.T) {
	for home, want := range map[string]string{"//evil.example": "/", "https://x": "/", "\\evil": "/", "/\\evil": "/", "/home": "/home"} {
		if got := config(t, string(web.ServiceWorker(web.Options{Home: home})))["home"]; got != want {
			t.Errorf("%q: home %v, want %q", home, got, want)
		}
	}
}

func TestScript(t *testing.T) {
	w := get(t, web.Handler(web.Options{}), "GET", web.ScriptPath, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "export async function subscribe") {
		t.Fatalf("script: %d", w.Code)
	}
	if got := w.Header().Get("Content-Type"); got != "text/javascript; charset=utf-8" {
		t.Errorf("Content-Type %q", got)
	}
}

func TestNotFoundAndMethod(t *testing.T) {
	h := web.Handler(web.Options{})
	if w := get(t, h, "GET", "/other", nil); w.Code != http.StatusNotFound {
		t.Errorf("/other: %d", w.Code)
	}
	w := get(t, h, "POST", web.ServiceWorkerPath, nil)
	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") == "" {
		t.Errorf("POST: %d allow %q", w.Code, w.Header().Get("Allow"))
	}
}

func TestScriptsParse(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	dir := t.TempDir()
	sub, err := os.ReadFile("subscribe.js")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"sw.js": web.ServiceWorker(web.Options{Title: "T"}), "subscribe.mjs": sub}
	for name, b := range files {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(node, "--check", p).CombinedOutput(); err != nil {
			t.Errorf("%s: %v\n%s", name, err, out)
		}
	}
}

func TestNoAppNames(t *testing.T) {
	sub, _ := os.ReadFile("subscribe.js")
	for name, b := range map[string]string{"service worker": string(web.ServiceWorker(web.Options{})), "subscribe.js": string(sub)} {
		if strings.Contains(strings.ToLower(b), "agora") {
			t.Errorf("%s names an app", name)
		}
	}
}

func TestSWGuards(t *testing.T) {
	sw := swSource(t)
	for _, s := range []string{"postMessage", "'navigate'", "sameOrigin", "cfg.appBadge"} {
		if !strings.Contains(sw, s) {
			t.Errorf("sw.js lacks %q", s)
		}
	}
}
