package push_test

// The sender against a mock push service (retries, Gone, clear pushes).
// The mock decrypts every push (RFC 8291) so the tests read the
// notification that would be shown.

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Kolonnade/Kampanile/push"
	"github.com/Kolonnade/Kampanile/vapid"
)

// received is one push the mock service took.
type received struct {
	Host     string
	Header   http.Header
	Plain    []byte // decrypted payload
	Endpoint string
}

// mockService is a push service: every request, to any host, reaches it.
// reply picks each response; it defaults to 201.
type mockService struct {
	t     *testing.T
	srv   *httptest.Server
	mu    sync.Mutex
	got   []received
	keys  map[string]*ecdh.PrivateKey // endpoint -> the browser's key
	auths map[string][]byte
	reply func(n int, r *http.Request) (int, http.Header)
}

func newMock(t *testing.T) *mockService {
	m := &mockService{t: t, keys: map[string]*ecdh.PrivateKey{}, auths: map[string][]byte{}}
	m.srv = httptest.NewServer(http.HandlerFunc(m.serve))
	t.Cleanup(m.srv.Close)
	return m
}

func (m *mockService) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	endpoint := "http://" + r.Host + r.URL.Path
	m.mu.Lock()
	n := len(m.got)
	key, auth := m.keys[endpoint], m.auths[endpoint]
	reply := m.reply
	m.mu.Unlock()
	status, h := http.StatusCreated, http.Header{}
	if reply != nil {
		status, h = reply(n, r)
	}
	var plain []byte
	if key != nil {
		var err error
		if plain, err = decrypt(key, auth, body); err != nil {
			m.t.Errorf("push to %s: decrypt: %v", endpoint, err)
		}
	}
	m.mu.Lock()
	m.got = append(m.got, received{Host: r.Host, Header: r.Header.Clone(), Plain: plain, Endpoint: endpoint})
	m.mu.Unlock()
	for k, v := range h {
		w.Header()[k] = v
	}
	w.WriteHeader(status)
}

func (m *mockService) all() []received {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]received(nil), m.got...)
}

// client sends every request to the mock, whatever the endpoint's host,
// so endpoints can look like real push services.
func (m *mockService) client() *http.Client {
	addr := m.srv.Listener.Addr().String()
	return &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}}
}

// subscribe makes a browser subscription on host.
func (m *mockService) subscribe(t *testing.T, host string) push.Subscription {
	t.Helper()
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	auth := make([]byte, 16)
	_, _ = rand.Read(auth)
	id := make([]byte, 8)
	_, _ = rand.Read(id)
	endpoint := "http://" + host + "/push/" + hex.EncodeToString(id)
	m.mu.Lock()
	m.keys[endpoint], m.auths[endpoint] = k, auth
	m.mu.Unlock()
	return push.Subscription{Endpoint: endpoint, P256dh: base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes()),
		Auth: base64.RawURLEncoding.EncodeToString(auth)}
}

// decrypt opens an aes128gcm Web Push message (RFC 8188, RFC 8291).
func decrypt(ua *ecdh.PrivateKey, authSecret, body []byte) ([]byte, error) {
	if len(body) < 21 {
		return nil, io.ErrUnexpectedEOF
	}
	salt := body[:16]
	idLen := int(body[20])
	asPub := body[21 : 21+idLen]
	ct := body[21+idLen:]
	pub, err := ecdh.P256().NewPublicKey(asPub)
	if err != nil {
		return nil, err
	}
	secret, err := ua.ECDH(pub)
	if err != nil {
		return nil, err
	}
	mac := func(key []byte, parts ...[]byte) []byte {
		h := hmac.New(sha256.New, key)
		for _, p := range parts {
			h.Write(p)
		}
		return h.Sum(nil)
	}
	prkKey := mac(authSecret, secret)
	info := append(append(append([]byte("WebPush: info\x00"), ua.PublicKey().Bytes()...), asPub...), 1)
	ikm := mac(prkKey, info)
	prk := mac(salt, ikm)
	cek := mac(prk, []byte("Content-Encoding: aes128gcm\x00\x01"))[:16]
	nonce := mac(prk, []byte("Content-Encoding: nonce\x00\x01"))[:12]
	_ = binary.BigEndian.Uint32(body[16:20]) // record size
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return nil, err
	}
	i := len(plain) - 1
	for i >= 0 && plain[i] == 0 {
		i--
	}
	if i < 0 || plain[i] != 2 {
		return nil, io.ErrUnexpectedEOF
	}
	return plain[:i], nil
}

func sender(t *testing.T, m *mockService) (*push.Sender, *[]time.Duration) {
	t.Helper()
	k, err := vapid.Generate()
	if err != nil {
		t.Fatal(err)
	}
	k.Subject = "mailto:ops@example.com"
	var slept []time.Duration
	return &push.Sender{Keys: k, HTTPClient: m.client(), Backoff: time.Second,
		Sleep: func(_ context.Context, d time.Duration) { slept = append(slept, d) }}, &slept
}

func TestSend(t *testing.T) {
	ctx := context.Background()
	mock := newMock(t)
	s, slept := sender(t, mock)
	body := []byte(`{"web_push":8030,"notification":{"title":"t","navigate":"https://app.example/","tag":"x"}}`)

	// Success: the headers a push service needs; no Topic unless set.
	ok := mock.subscribe(t, "fcm.googleapis.com")
	if r := s.Send(ctx, ok, body); r != push.Delivered {
		t.Fatalf("send: %v", r)
	}
	req := mock.all()[0]
	if string(req.Plain) != string(body) {
		t.Fatalf("decrypted %q", req.Plain)
	}
	h := req.Header
	if h.Get("Content-Encoding") != "aes128gcm" || h.Get("TTL") == "" || h.Get("Topic") != "" || !strings.HasPrefix(h.Get("Authorization"), "vapid t=") {
		t.Fatalf("headers: %v", h)
	}
	jwt := strings.TrimPrefix(strings.Split(h.Get("Authorization"), ",")[0], "vapid t=")
	claims, _ := base64.RawURLEncoding.DecodeString(strings.Split(jwt, ".")[1])
	if !strings.Contains(string(claims), `"sub":"mailto:ops@example.com"`) {
		t.Fatalf("VAPID claims: %s", claims)
	}
	s.Topic = "unread"
	s.Send(ctx, ok, body)
	if got := mock.all()[1].Header.Get("Topic"); got != "unread" {
		t.Fatalf("Topic %q", got)
	}

	// 5xx and 429 are retried with backoff; Retry-After is honored.
	start := len(mock.all())
	mock.reply = func(n int, r *http.Request) (int, http.Header) {
		switch n - start {
		case 0:
			return http.StatusServiceUnavailable, nil
		case 1:
			return http.StatusTooManyRequests, http.Header{"Retry-After": {"7"}}
		case 2:
			return http.StatusInternalServerError, nil
		}
		return http.StatusCreated, nil
	}
	if r := s.Send(ctx, ok, body); r != push.Delivered {
		t.Fatalf("send after retries: %v", r)
	}
	if n := len(mock.all()) - start; n != 4 {
		t.Fatalf("%d attempts, want 4", n)
	}
	if want := []time.Duration{time.Second, 7 * time.Second, 4 * time.Second}; len(*slept) != 3 || (*slept)[0] != want[0] || (*slept)[1] != want[1] || (*slept)[2] != want[2] {
		t.Fatalf("backoff %v, want %v", *slept, want)
	}

	// A service that keeps failing: given up after push.Attempts.
	start = len(mock.all())
	mock.reply = func(int, *http.Request) (int, http.Header) { return http.StatusBadGateway, nil }
	if r := s.Send(ctx, ok, body); r != push.Failed {
		t.Fatalf("send to a failing service: %v", r)
	}
	if n := len(mock.all()) - start; n != push.Attempts {
		t.Fatalf("%d attempts, want %d", n, push.Attempts)
	}

	// 410 and 404 are Gone, without retrying.
	for _, status := range []int{http.StatusGone, http.StatusNotFound} {
		dead := mock.subscribe(t, "updates.push.services.mozilla.com")
		start = len(mock.all())
		mock.reply = func(int, *http.Request) (int, http.Header) { return status, nil }
		if r := s.Send(ctx, dead, body); r != push.Gone {
			t.Fatalf("%d: %v", status, r)
		}
		if n := len(mock.all()) - start; n != 1 {
			t.Fatalf("%d: %d attempts, want 1", status, n)
		}
	}
}

// fakeSubs is an app's store.
type fakeSubs struct {
	mu      sync.Mutex
	batches [][]push.Batch // one per Due call
	calls   int
	success []string
	deleted []string
}

func (f *fakeSubs) Due(_ context.Context, limit int) ([]push.Batch, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if len(f.batches) == 0 {
		return nil, nil
	}
	b := f.batches[0]
	f.batches = f.batches[1:]
	if len(b) > limit {
		return nil, errors.New("over limit")
	}
	return b, nil
}

func (f *fakeSubs) MarkSuccess(_ context.Context, endpoint string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.success = append(f.success, endpoint)
	return nil
}

func (f *fakeSubs) Delete(_ context.Context, endpoint string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleted = append(f.deleted, endpoint)
	return nil
}

func TestRunOnce(t *testing.T) {
	mock := newMock(t)
	s, _ := sender(t, mock)
	live := mock.subscribe(t, "fcm.googleapis.com")
	dead := mock.subscribe(t, "updates.push.services.mozilla.com")
	mock.reply = func(_ int, r *http.Request) (int, http.Header) {
		if strings.Contains(r.Host, "mozilla") {
			return http.StatusGone, nil
		}
		return http.StatusCreated, nil
	}
	msg := push.Message{Title: "Hi", Body: "there", URL: "https://app.example/x", Tag: push.Tag("unread", "u1"), Badge: 2}
	f := &fakeSubs{batches: [][]push.Batch{{{Message: msg, Subscriptions: []push.Subscription{live, dead}}}}}
	if n := s.RunOnce(context.Background(), f); n != 1 {
		t.Fatalf("RunOnce = %d, want 1", n)
	}
	if len(f.success) != 1 || f.success[0] != live.Endpoint || len(f.deleted) != 1 || f.deleted[0] != dead.Endpoint {
		t.Fatalf("success %v deleted %v", f.success, f.deleted)
	}
	want, _ := json.Marshal(push.BuildPayload(msg))
	for _, r := range mock.all() {
		if string(r.Plain) != string(want) {
			t.Fatalf("payload %s, want %s", r.Plain, want)
		}
	}
}

func TestRunOnceDrains(t *testing.T) {
	mock := newMock(t)
	s, _ := sender(t, mock)
	sub := mock.subscribe(t, "fcm.googleapis.com")
	one := push.Batch{Message: push.Message{Title: "t", URL: "https://app.example/", Tag: "x"}, Subscriptions: []push.Subscription{sub}}
	full := make([]push.Batch, push.DueLimit)
	for i := range full {
		full[i] = one
	}
	f := &fakeSubs{batches: [][]push.Batch{full, {one}}}
	if n := s.RunOnce(context.Background(), f); n != push.DueLimit+1 {
		t.Fatalf("RunOnce = %d, want %d", n, push.DueLimit+1)
	}
	if f.calls != 2 {
		t.Fatalf("Due called %d times, want 2", f.calls)
	}
}

func TestClear(t *testing.T) {
	mock := newMock(t)
	s, _ := sender(t, mock)
	chrome := mock.subscribe(t, "fcm.googleapis.com")
	apple := mock.subscribe(t, "web.push.apple.com")
	if n := s.Clear(context.Background(), []push.Subscription{chrome, apple}, "unread-u1"); n != 1 {
		t.Fatalf("Clear = %d, want 1", n)
	}
	got := mock.all()
	if len(got) != 1 || got[0].Endpoint != chrome.Endpoint {
		t.Fatalf("clear pushes: %+v", got)
	}
	if string(got[0].Plain) != string(push.ClearPayload("unread-u1")) {
		t.Fatalf("clear payload %s", got[0].Plain)
	}
	var c map[string]string
	if err := json.Unmarshal(got[0].Plain, &c); err != nil || c["type"] != "clear" || c["tag"] != "unread-u1" {
		t.Fatalf("clear payload %s", got[0].Plain)
	}
}

func TestCheckEndpoint(t *testing.T) {
	for _, ok := range []string{"https://fcm.googleapis.com/fcm/send/abc", "https://jmt17.google.com/fcm/send/abc", "https://web.push.apple.com/QF", "https://updates.push.services.mozilla.com/wpush/v2/x", "https://wns2-bl2p.notify.windows.com/w/?token=x"} {
		if err := push.CheckEndpoint(ok, push.DefaultHosts); err != nil {
			t.Errorf("%s: %v", ok, err)
		}
	}
	for _, bad := range []string{"http://fcm.googleapis.com/x", "https://evil.example/x", "https://fcm.googleapis.com.evil.example/x", "https://127.0.0.1/x", "https://notgoogle.com/x",
		"https://fcm.googleapis.com:8443/x", "https://user@fcm.googleapis.com/x", "not a url", "https://evilgoogleapis.com/x",
		// Google's domains also run other people's code.
		"https://script.google.com/macros/s/x/exec", "https://storage.googleapis.com/bucket/x", "https://fcm.googleapis.com/fcm/send/../../x",
		"https://script.google.com/fcm/send/%2e%2e/%2e%2e/macros/s/x/exec"} {
		if err := push.CheckEndpoint(bad, push.DefaultHosts); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

func TestDeviceName(t *testing.T) {
	for ua, want := range map[string]string{
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_4 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.4 Mobile/15E148 Safari/604.1": "Safari on iPhone",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:133.0) Gecko/20100101 Firefox/133.0":                                                        "Firefox on Windows",
		"Mozilla/5.0 (Linux; Android 14) AppleWebKit/537.36 Chrome/131.0 Mobile Safari/537.36":                                                    "Chrome on Android",
		"": "Unknown device",
	} {
		if got := push.DeviceName(ua); got != want {
			t.Errorf("%q: %q, want %q", ua, got, want)
		}
	}
}

func TestDecodeSubscription(t *testing.T) {
	k, _ := ecdh.P256().GenerateKey(rand.Reader)
	p256 := base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes())
	auth := base64.RawURLEncoding.EncodeToString(make([]byte, 16))
	js := func(endpoint, p, a, extra string) []byte {
		return []byte(`{"endpoint":"` + endpoint + `","expirationTime":null,"keys":{"p256dh":"` + p + `","auth":"` + a + `"}` + extra + `}`)
	}
	good := "https://fcm.googleapis.com/fcm/send/abc"
	sub, err := push.DecodeSubscription(js(good, p256, auth, ""), nil)
	if err != nil || sub.Endpoint != good || sub.P256dh != p256 || sub.Auth != auth {
		t.Fatalf("good: %+v %v", sub, err)
	}
	for name, data := range map[string][]byte{
		"unknown field": js(good, p256, auth, `,"x":1`),
		"evil host":     js("https://evil.example/x", p256, auth, ""),
		"short p256dh":  js(good, base64.RawURLEncoding.EncodeToString(make([]byte, 64)), auth, ""),
		"not on curve":  js(good, base64.RawURLEncoding.EncodeToString(append([]byte{4}, make([]byte, 64)...)), auth, ""),
		"short auth":    js(good, p256, base64.RawURLEncoding.EncodeToString(make([]byte, 8)), ""),
	} {
		if _, err := push.DecodeSubscription(data, nil); !errors.Is(err, push.ErrBadSubscription) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestApple(t *testing.T) {
	if !(push.Subscription{Endpoint: "https://web.push.apple.com/QF"}).Apple() {
		t.Error("apple")
	}
	for _, e := range []string{"https://fcm.googleapis.com/x", "https://evilpush.apple.com/x", "https://push.apple.com.evil.example/x"} {
		if (push.Subscription{Endpoint: e}).Apple() {
			t.Errorf("%s is not Apple", e)
		}
	}
}

func TestSchema(t *testing.T) {
	for _, s := range []string{"CREATE TABLE push_subscriptions", "endpoint", "UNIQUE"} {
		if !strings.Contains(push.Schema, s) {
			t.Errorf("schema lacks %q", s)
		}
	}
}

// A key no push can be encrypted for is a dead subscription, not one to
// retry.
func TestSendBadKey(t *testing.T) {
	mock := newMock(t)
	s, slept := sender(t, mock)
	sub := mock.subscribe(t, "fcm.googleapis.com")
	sub.P256dh = base64.RawURLEncoding.EncodeToString(append([]byte{4}, make([]byte, 64)...))
	if r := s.Send(context.Background(), sub, []byte("{}")); r != push.Gone {
		t.Fatalf("Send = %v, want gone", r)
	}
	if len(*slept) != 0 || len(mock.all()) != 0 {
		t.Fatalf("slept %v, sent %d", *slept, len(mock.all()))
	}
}

// One person's stuck device holds up nobody else.
func TestRunOnceOneStuckPerson(t *testing.T) {
	mock := newMock(t)
	s, _ := sender(t, mock)
	stuck, fine := mock.subscribe(t, "updates.push.services.mozilla.com"), mock.subscribe(t, "fcm.googleapis.com")
	release, delivered := make(chan struct{}), make(chan struct{})
	mock.reply = func(_ int, r *http.Request) (int, http.Header) {
		if strings.Contains(r.Host, "mozilla") {
			<-release
		} else {
			close(delivered)
		}
		return http.StatusCreated, nil
	}
	f := &fakeSubs{batches: [][]push.Batch{{{Subscriptions: []push.Subscription{stuck}}, {Subscriptions: []push.Subscription{fine}}}}}
	done := make(chan int)
	go func() { done <- s.RunOnce(context.Background(), f) }()
	select {
	case <-delivered:
	case <-time.After(10 * time.Second):
		t.Error("the second person waited for the first")
	}
	close(release)
	if n := <-done; n != 2 || len(f.success) != 2 {
		t.Fatalf("sent %d, delivered %v", n, f.success)
	}
}
