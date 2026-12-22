# Kampanile

Web push and scheduled notifications for your own Go app: VAPID keys, a sender that cleans up after itself, the maths for "this evening at 7 in their time zone", and the service worker the browser needs.

The bell tower of [Kolonnade](https://github.com/Kolonnade). A campanile rang at set hours to tell the town what it needed to know; this library rings when it suits the person listening, not the moment something happens.

Like [Portiko](https://github.com/Kolonnade/Portiko) and [Poikile](https://github.com/Kolonnade/Poikile), the name carries a **K**, and the K stands for **key**. Web push runs on keys: your server signs every push with its VAPID key pair, each browser hands over its own key and secret so every message is encrypted to that one device, and unsubscribe links are signed with an HMAC key.

> **Status: extracted from [Agora](https://github.com/Kolonnade/Agora); not tagged yet** (issue [0001](issues/0001.md)).

## What it does

- **Keys.** Generate a VAPID pair, load it from the environment (all three variables or none), and refuse to start on a partial set or a mismatched pair.
- **Send.** Deliver an encrypted push with retries and `Retry-After`, and tell your app when a subscription is gone (404/410) so it can delete the row.
- **Guard.** Accept subscriptions only for the real push services (Google, Mozilla, Apple, Microsoft), so a stored endpoint can't point your server at anything else.
- **Shape.** Build a Declarative Web Push payload (title, body, link, tag), with an app badge only if you ask for one.
- **Schedule.** Work out the next due time for "every evening at 19:00" or "Saturdays at 14:00" in an IANA time zone, safely across daylight-saving changes, with quiet hours and a "soon, but not now" path.
- **Unsubscribe.** Make and check stateless HMAC tokens for one-click unsubscribe links, with the RFC 8058 headers.
- **Browser.** Serve an embedded service worker and subscribe script: permission asked only on a click (Safari), the iOS Home Screen path, and a tap that opens the right page in a tab you already have.
  When the person is back, `closeShown()` closes every shown notification and clears the badge; `closeShown({ tag: 'group-42' })` closes only those with exactly that tag and leaves the badge alone (`badge: true` clears it too).

## What it does not do

Kampanile never decides who is told about what, and it has no database. Your app keeps its subscriptions, items and preferences in its own tables, implements a small `Subscriptions` interface, and decides what each notification says. A reference migration shows one way to store subscriptions.

It doesn't send email. Apps send their own mail; the unsubscribe helpers work for both.

## Packages

- `vapid`: generate a key pair, load it from the environment (all three or none), check the pair; the private key never prints.
- `push`: the sender with retries, the endpoint allowlist, subscription decoding, the payload builder, the `Subscriptions` interface and its poller, and a reference schema.
- `schedule`: next daily or weekly due time in a time zone, once-a-day checks, quiet hours, the "soon" path.
- `unsubscribe`: signed one-click tokens and `List-Unsubscribe` headers.
- `web`: the embedded `sw.js` and subscribe module, and an `http.Handler` that serves them at root scope.

```go
keys, err := vapid.FromEnv() // VAPID_PUBLIC_KEY, VAPID_PRIVATE_KEY, VAPID_SUBJECT
if err != nil {
	log.Fatal(err)
}

h := web.Handler(web.Options{Title: "My app", Icon: "/icon-192.png"})
mux.Handle("GET /sw.js", h)
mux.Handle("GET /kampanile/", h) // /kampanile/subscribe.js

if keys.On() {
	s := &push.Sender{Keys: keys, Topic: "unread"}
	go s.Run(ctx, mySubscriptions, 0) // your store implements push.Subscriptions
}

// The evening digest: next 19:00 in their zone, DST-safe.
due := schedule.NextLocal(time.Now(), user.TimeZone, 19)

// One-click unsubscribe in the email.
key := unsubscribe.Key(serverSecret, "myapp/digest-unsubscribe")
link := baseURL + "/unsubscribe/" + unsubscribe.Token(key, "email_digest", user.ID)
headers := unsubscribe.Headers(link)
_, _ = due, headers
```

Import path: `github.com/Kolonnade/Kampanile`.

Import these; don't copy them. If you need something that isn't exported, open an issue asking for a public API.

## Used by

- [Agora](https://github.com/Kolonnade/Agora), where this code started.
- Another app, with a Go backend and a separate web app.

## License

MIT. See [LICENSE](LICENSE).
