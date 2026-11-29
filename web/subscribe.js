/* Kampanile subscribe script (ES module, no dependencies).
 *
 *   import { support, subscribe } from '/kampanile/subscribe.js';
 *   button.addEventListener('click', async () => {
 *     const json = await subscribe(vapidPublicKey);
 *     await fetch('/your/api/push/subscriptions', { method: 'POST', body: JSON.stringify(json) });
 *   });
 *
 * Call subscribe() directly in a click handler: Safari allows the
 * permission prompt only inside a user gesture, so it asks first, before
 * anything is awaited. On iOS (16.4+) web notifications work only for a web
 * app added to the Home Screen; support() reports 'ios-home-screen'
 * otherwise. The app POSTs the subscription JSON to its own server.
 */

function nav() { return typeof navigator !== 'undefined' ? navigator : {}; }

function ios() {
  var n = nav();
  var ua = n.userAgent || '';
  return /iPad|iPhone|iPod/.test(ua) || (n.platform === 'MacIntel' && n.maxTouchPoints > 1);
}

function standalone() {
  var n = nav();
  return n.standalone === true || (typeof window !== 'undefined' && window.matchMedia && window.matchMedia('(display-mode: standalone)').matches);
}

/** support reports whether this browser can subscribe: {ok, reason}, reason
 * one of 'ios-home-screen', 'unsupported', 'denied' or ''. */
export function support() {
  if (ios() && !standalone()) { return { ok: false, reason: 'ios-home-screen' }; }
  if (!nav().serviceWorker || typeof window === 'undefined' || !window.PushManager || !window.Notification) {
    return { ok: false, reason: 'unsupported' };
  }
  if (window.Notification.permission === 'denied') { return { ok: false, reason: 'denied' }; }
  return { ok: true, reason: '' };
}

function fail(code, message) {
  var e = new Error(message);
  e.code = code;
  return e;
}

function keyBytes(b64) {
  var pad = new Array((4 - b64.length % 4) % 4 + 1).join('=');
  var raw = atob((b64 + pad).replace(/-/g, '+').replace(/_/g, '/'));
  var out = new Uint8Array(raw.length);
  for (var i = 0; i < raw.length; i++) { out[i] = raw.charCodeAt(i); }
  return out;
}

/** current is this browser's push subscription, or null. */
export async function current(swPath = '/sw.js') {
  if (!nav().serviceWorker) { return null; }
  var reg = await nav().serviceWorker.getRegistration('/');
  if (!reg || !reg.pushManager) { return null; }
  void swPath;
  return reg.pushManager.getSubscription();
}

/** subscribe asks for permission, registers the worker at scope '/', and
 * returns the subscription's toJSON(). It reuses an existing subscription.
 * Errors carry .code: 'denied', 'dismissed', 'unsupported' or
 * 'ios-home-screen'. */
export async function subscribe(vapidPublicKey, { swPath = '/sw.js' } = {}) {
  // First statement, before any await: Safari allows the prompt only here.
  // Older Safari takes a callback; newer browsers return a promise.
  var permission = (typeof window !== 'undefined' && window.Notification) ? new Promise(function (resolve) {
    var asked = window.Notification.requestPermission(resolve);
    if (asked && asked.then) { asked.then(resolve, function () { resolve('default'); }); }
  }) : null;
  var s = support();
  if (!s.ok && s.reason !== 'denied') { throw fail(s.reason, 'Push notifications are not available in this browser.'); }
  if (!permission) { throw fail('unsupported', 'Push notifications are not available in this browser.'); }
  var p = await permission;
  if (p === 'denied') { throw fail('denied', 'Notifications are blocked in this browser’s settings.'); }
  if (p !== 'granted') { throw fail('dismissed', 'Notifications stay off.'); }
  await nav().serviceWorker.register(swPath, { scope: '/' });
  var reg = await nav().serviceWorker.ready;
  var sub = await reg.pushManager.getSubscription();
  if (!sub) {
    sub = await reg.pushManager.subscribe({ userVisibleOnly: true, applicationServerKey: keyBytes(vapidPublicKey) });
  }
  return sub.toJSON();
}

/** unsubscribe removes this browser's subscription and returns its
 * endpoint (for the app to delete), or null if there was none. */
export async function unsubscribe(swPath = '/sw.js') {
  var sub = await current(swPath);
  if (!sub) { return null; }
  var endpoint = sub.endpoint;
  try { await sub.unsubscribe(); } catch (e) {}
  return endpoint;
}

/** listenForNavigate goes to a notification's page when the worker asks a
 * tab it doesn't control. It returns a function that stops listening. */
export function listenForNavigate() {
  var sw = nav().serviceWorker;
  if (!sw || !sw.addEventListener) { return function () {}; }
  var handler = function (ev) {
    var m = ev.data || {};
    if (m.type !== 'navigate' || typeof m.url !== 'string') { return; }
    var a = document.createElement('a');
    a.href = m.url;
    if (a.protocol + '//' + a.host === window.location.protocol + '//' + window.location.host) { window.location.href = a.href; }
  };
  sw.addEventListener('message', handler);
  return function () { sw.removeEventListener('message', handler); };
}

/** closeShown closes this browser's shown notifications: the person is back.
 * With {tag} it closes only those with exactly that tag (e.g. the page now on
 * screen) and leaves the app badge alone; with no tag it closes all and clears
 * the badge. {badge: true|false} overrides the badge choice. It never
 * registers the worker. */
export function closeShown({ tag, badge } = {}) {
  var n = nav();
  var hasTag = typeof tag === 'string' && tag !== '';
  var clearBadge = badge === undefined ? !hasTag : badge === true;
  if (n.serviceWorker && n.serviceWorker.getRegistration) {
    n.serviceWorker.getRegistration('/').then(function (reg) {
      if (!reg || !reg.getNotifications) { return; }
      return reg.getNotifications(hasTag ? { tag: tag } : undefined).then(function (list) {
        list.filter(function (x) { return !hasTag || x.tag === tag; }).forEach(function (x) { x.close(); });
      });
    })['catch'](function () {});
  }
  if (clearBadge && n.clearAppBadge) {
    try { n.clearAppBadge()['catch'](function () {}); } catch (e) {}
  }
}
