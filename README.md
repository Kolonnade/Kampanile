# Kampanile

Web push and scheduled notifications for your own Go app: VAPID keys, a sender that cleans up after itself, the maths for "this evening at 7 in their time zone", and the service worker the browser needs.

The bell tower of [Kolonnade](https://github.com/Kolonnade). A campanile rang at set hours to tell the town what it needed to know; this library rings when it suits the person listening, not the moment something happens.

Like [Portiko](https://github.com/Kolonnade/Portiko) and [Poikile](https://github.com/Kolonnade/Poikile), the name carries a **K**, and the K stands for **key**. Web push runs on keys: your server signs every push with its VAPID key pair, each browser hands over its own key and secret so every message is encrypted to that one device, and unsubscribe links are signed with an HMAC key.

> **Status: starting.** The code is being extracted from [Agora](https://github.com/Kolonnade/Agora)'s push and digest (issue [0001](issues/0001.md)). Nothing is tagged yet.

## What it does

- **Keys.** Generate a VAPID pair, load it from the environment (all three variables or none), and refuse to start on a partial set or a mismatched pair.
- **Send.** Deliver an encrypted push with retries and `Retry-After`, and tell your app when a subscription is gone (404/410) so it can delete the row.
- **Guard.** Accept subscriptions only for the real push services (Google, Mozilla, Apple, Microsoft), so a stored endpoint can't point your server at anything else.
- **Shape.** Build a Declarative Web Push payload (title, body, link, tag), with an app badge only if you ask for one.
- **Schedule.** Work out the next due time for "every evening at 19:00" or "Saturdays at 14:00" in an IANA time zone, safely across daylight-saving changes, with quiet hours and a "soon, but not now" path.
- **Unsubscribe.** Make and check stateless HMAC tokens for one-click unsubscribe links, with the RFC 8058 headers.
- **Browser.** Serve an embedded service worker and subscribe script: permission asked only on a click (Safari), the iOS Home Screen path, and a tap that opens the right page in a tab you already have.

## What it does not do

Kampanile never decides who is told about what, and it has no database. Your app keeps its subscriptions, items and preferences in its own tables, implements a small `Subscriptions` interface, and decides what each notification says. A reference migration shows one way to store subscriptions.

It doesn't send email. Apps send their own mail; the unsubscribe helpers work for both.

## Packages (planned)

- `vapid`: key generation, env config, the key-pair check.
- `push`: the sender, endpoint allowlist, payload builder, the `Subscriptions` interface.
- `schedule`: next due time, quiet hours, the "soon" path.
- `unsubscribe`: tokens and `List-Unsubscribe` headers.
- `web`: the embedded `sw.js` and subscribe script, and an `http.Handler` that serves them at root scope.

Import path: `github.com/Kolonnade/Kampanile`.

Import these; don't copy them. If you need something that isn't exported, open an issue asking for a public API.

## Used by

- [Agora](https://github.com/Kolonnade/Agora), where this code started.
- Couple Dozen groups (CommunityBackend and GroupsWeb).

## License

MIT. See [LICENSE](LICENSE).
