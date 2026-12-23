// Package push sends Web Push notifications: the sender with its retries,
// the endpoint allowlist, the Declarative Web Push payload, and an
// optional poller over the app's own Subscriptions.
//
// Kampanile keeps no state. Send reports Gone for a dead subscription
// (404/410); the caller deletes it (RunOnce does, through Subscriptions).
package push

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/Kolonnade/Kampanile/vapid"
)

// Defaults.
const (
	// Attempts is how many times one push is tried on 429, 5xx and
	// network errors.
	Attempts = 4
	// DefaultTTL is how long a push service keeps an undelivered push, in
	// seconds.
	DefaultTTL = 24 * 60 * 60
	// PreviewRunes is about how long a message preview is.
	PreviewRunes = 120
	// DueLimit is how many batches RunOnce asks Due for at a time.
	DueLimit = 50
	// DefaultPollEvery is Run's interval.
	DefaultPollEvery = 20 * time.Second
	// Workers is how many people RunOnce sends to at the same time.
	Workers = 8
	// PersonTimeout is how long RunOnce spends on one person's
	// subscriptions, retries included, so one slow device can't hold up
	// everybody's next notifications.
	PersonTimeout = 2 * time.Minute
)

// Result is what happened to one push.
type Result int

const (
	Delivered Result = iota // the push service took it
	Gone                    // 404/410, or a key no push can be encrypted for: delete it
	Failed                  // anything else, after retries
)

func (r Result) String() string {
	switch r {
	case Delivered:
		return "delivered"
	case Gone:
		return "gone"
	case Failed:
		return "failed"
	}
	return "Result(" + strconv.Itoa(int(r)) + ")"
}

// HTTPClient sends the requests (an *http.Client satisfies it).
type HTTPClient interface {
	Do(*http.Request) (*http.Response, error)
}

// Sender sends encrypted pushes signed with Keys.
type Sender struct {
	Keys vapid.Keys
	// Topic, if set, lets a push service replace an undelivered push with
	// a newer one for the same device: at most 32 URL-safe characters.
	Topic string
	// TTL in seconds; 0 is DefaultTTL.
	TTL int
	// HTTPClient sends the requests; nil is a client with a 15 s timeout
	// that never follows redirects (a 3xx is Failed).
	HTTPClient HTTPClient
	// Sleep waits between retries; nil is a context-aware time.Sleep.
	// Tests replace it.
	Sleep func(ctx context.Context, d time.Duration)
	// Backoff is the first retry delay (doubled each attempt); 0 is 1 s.
	Backoff time.Duration
	Log     *slog.Logger
}

// Send sends one encrypted push to one subscription. 2xx is Delivered;
// 404 and 410 are Gone, not retried (the caller deletes the
// subscription); 429, 5xx and network errors are retried with doubling
// backoff, honouring Retry-After up to a minute. It logs the push
// service's host, never the endpoint or keys. A subscription whose key is not
// a P-256 point can never be sent to: it is Gone at once.
//
// Send does not check sub.Endpoint: pass only subscriptions that came
// through DecodeSubscription (or CheckEndpoint) before they were stored.
func (s *Sender) Send(ctx context.Context, sub Subscription, body []byte) Result {
	backoff := s.Backoff
	if backoff <= 0 {
		backoff = time.Second
	}
	ttl := s.TTL
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	host := hostOf(sub.Endpoint)
	if !validKey(sub.P256dh) {
		s.log().Info("push: subscription has an invalid key", "service", host)
		return Gone
	}
	for attempt := 1; ; attempt++ {
		opts := &webpush.Options{
			HTTPClient:      s.client(),
			Subscriber:      s.Keys.Subscriber(), // the library adds mailto: itself
			VAPIDPublicKey:  s.Keys.PublicKey,
			VAPIDPrivateKey: s.Keys.PrivateKey.Reveal(),
			TTL:             ttl,
			Urgency:         webpush.UrgencyNormal,
		}
		if s.Topic != "" {
			opts.Topic = s.Topic
		}
		resp, err := webpush.SendNotificationWithContext(ctx, body, &webpush.Subscription{
			Endpoint: sub.Endpoint, Keys: webpush.Keys{P256dh: sub.P256dh, Auth: sub.Auth},
		}, opts)
		status := 0
		var retryAfter time.Duration
		if resp != nil {
			status = resp.StatusCode
			retryAfter = parseRetryAfter(resp.Header.Get("Retry-After"))
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
			resp.Body.Close()
		}
		switch {
		case err == nil && status >= 200 && status < 300:
			return Delivered
		case err == nil && (status == http.StatusNotFound || status == http.StatusGone):
			s.log().Info("push: subscription gone", "service", host, "status", status)
			return Gone
		case (err != nil || status == http.StatusTooManyRequests || status >= 500) && attempt < Attempts && ctx.Err() == nil:
			wait := backoff << (attempt - 1)
			if retryAfter > wait && retryAfter <= time.Minute {
				wait = retryAfter
			}
			s.sleep(ctx, wait)
		default:
			s.log().Warn("push: not delivered", "service", host, "status", status, "err", err, "attempts", attempt)
			return Failed
		}
	}
}

// Batch is one notification for one person, and their subscriptions.
type Batch struct {
	Message       Message
	Subscriptions []Subscription
}

// Subscriptions is the app's store, for RunOnce and Run.
//
// Due must claim what it returns (for example with FOR UPDATE SKIP LOCKED
// and marking the items pushed in the same transaction), so several
// pollers never send the same batch twice: delivery is at most once.
//
// RunOnce sends to several people at once, so MarkSuccess and Delete must be
// safe for concurrent use.
type Subscriptions interface {
	Due(ctx context.Context, limit int) ([]Batch, error)
	MarkSuccess(ctx context.Context, endpoint string) error
	Delete(ctx context.Context, endpoint string) error
}

// RunOnce claims every due batch and sends it to each of its
// subscriptions: Delivered marks success, Gone deletes the subscription.
// It works on up to Workers people at a time, each for at most PersonTimeout.
// It returns how many batches were sent.
func (s *Sender) RunOnce(ctx context.Context, subs Subscriptions) int {
	sent := 0
	for {
		batches, err := subs.Due(ctx, DueLimit)
		if err != nil {
			s.log().Error("push: due", "err", err)
			return sent
		}
		var wg sync.WaitGroup
		slots := make(chan struct{}, Workers)
		for _, b := range batches {
			body, err := json.Marshal(BuildPayload(b.Message))
			if err != nil {
				continue
			}
			sent++
			slots <- struct{}{}
			wg.Add(1)
			go func() {
				defer func() { <-slots; wg.Done() }()
				s.sendBatch(ctx, subs, b.Subscriptions, body)
			}()
		}
		wg.Wait()
		if len(batches) < DueLimit {
			return sent
		}
	}
}

// sendBatch sends one person's notification to each of their devices.
func (s *Sender) sendBatch(ctx context.Context, subs Subscriptions, to []Subscription, body []byte) {
	sendCtx, cancel := context.WithTimeout(ctx, PersonTimeout)
	defer cancel()
	for _, sub := range to {
		if sendCtx.Err() != nil {
			s.log().Warn("push: out of time for this person's other devices")
			return
		}
		switch s.Send(sendCtx, sub, body) {
		case Delivered:
			if err := subs.MarkSuccess(ctx, sub.Endpoint); err != nil {
				s.log().Error("push: record delivery", "err", err)
			}
		case Gone:
			if err := subs.Delete(ctx, sub.Endpoint); err != nil {
				s.log().Error("push: delete subscription", "err", err)
			}
		}
	}
}

// Run calls RunOnce every `every` (<= 0 is DefaultPollEvery) until ctx
// ends.
func (s *Sender) Run(ctx context.Context, subs Subscriptions, every time.Duration) {
	if every <= 0 {
		every = DefaultPollEvery
	}
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		s.RunOnce(ctx, subs)
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// ClearPayload is a silent push that closes the shown notification with
// tag: {"type":"clear","tag":tag}. The service worker handles it.
func ClearPayload(tag string) []byte {
	b, _ := json.Marshal(map[string]string{"type": "clear", "tag": tag})
	return b
}

// Clear closes a shown notification on every device that takes silent
// pushes, and returns how many were sent. Apple subscriptions are skipped:
// Safari shows something for every push, so never send it a silent one
// (there the next push replaces the old one by its tag, and the page
// closes it on return). Chrome limits silent pushes too, so send a clear
// only when a shown push was actually cleared.
func (s *Sender) Clear(ctx context.Context, subs []Subscription, tag string) int {
	body := ClearPayload(tag)
	n := 0
	for _, sub := range subs {
		if sub.Apple() {
			continue
		}
		s.Send(ctx, sub, body)
		n++
	}
	return n
}

func (s *Sender) client() HTTPClient {
	if s.HTTPClient != nil {
		return s.HTTPClient
	}
	return &http.Client{
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (s *Sender) sleep(ctx context.Context, d time.Duration) {
	if s.Sleep != nil {
		s.Sleep(ctx, d)
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func (s *Sender) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

func parseRetryAfter(v string) time.Duration {
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && n >= 0 {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return time.Until(t)
	}
	return 0
}

func hostOf(u string) string {
	p, err := url.Parse(u)
	if err != nil {
		return ""
	}
	return p.Host
}
