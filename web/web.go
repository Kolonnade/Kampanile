// Package web serves the browser side of Web Push: the service worker at
// /sw.js (root scope) and an ES module that subscribes.
//
// Mount the handler on both paths:
//
//	h := web.Handler(web.Options{Title: "My app", Icon: "/icon-192.png"})
//	mux.Handle("GET /sw.js", h)
//	mux.Handle("GET /kampanile/", h)
//
// The server owns the options: they are prepended to the worker as
// self.kampanileConfig, so changing them never changes the worker's URL.
package web

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// Paths the handler serves.
const (
	ServiceWorkerPath = "/sw.js"
	ScriptPath        = "/kampanile/subscribe.js"
)

//go:embed sw.js
var swJS []byte

//go:embed subscribe.js
var subscribeJS []byte

// Options configure the service worker.
type Options struct {
	Title     string // fallback notification title
	Icon      string // notification icon URL
	BadgeIcon string // monochrome badge image URL (Android)
	Tag       string // fallback tag; "" is "kampanile"
	Home      string // same-origin path for links that aren't; "" is "/"
	AppBadge  bool   // set and clear the app icon badge
}

func (o Options) normal() Options {
	if o.Tag == "" {
		o.Tag = "kampanile"
	}
	if !strings.HasPrefix(o.Home, "/") || strings.HasPrefix(o.Home, "//") || strings.HasPrefix(o.Home, "/\\") {
		o.Home = "/"
	}
	return o
}

// ServiceWorker is the worker served at /sw.js: the options as
// self.kampanileConfig, then sw.js.
func ServiceWorker(o Options) []byte {
	o = o.normal()
	cfg, _ := json.Marshal(struct {
		Title     string `json:"title"`
		Icon      string `json:"icon"`
		BadgeIcon string `json:"badgeIcon"`
		Tag       string `json:"tag"`
		Home      string `json:"home"`
		AppBadge  bool   `json:"appBadge"`
	}{o.Title, o.Icon, o.BadgeIcon, o.Tag, o.Home, o.AppBadge})
	var b bytes.Buffer
	b.WriteString("self.kampanileConfig = ")
	b.Write(cfg)
	b.WriteString(";\n")
	b.Write(swJS)
	return b.Bytes()
}

type file struct {
	name string
	body []byte
	etag string
	sw   bool
}

func newFile(name string, body []byte, sw bool) file {
	sum := sha256.Sum256(body)
	return file{name: name, body: body, etag: `"` + hex.EncodeToString(sum[:8]) + `"`, sw: sw}
}

// Handler serves ServiceWorkerPath and ScriptPath, GET and HEAD only.
func Handler(o Options) http.Handler {
	files := map[string]file{
		ServiceWorkerPath: newFile("sw.js", ServiceWorker(o), true),
		ScriptPath:        newFile("subscribe.js", subscribeJS, false),
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if f.sw {
			w.Header().Set("Service-Worker-Allowed", "/")
		}
		w.Header().Set("ETag", f.etag)
		http.ServeContent(w, r, f.name, time.Time{}, bytes.NewReader(f.body))
	})
}
