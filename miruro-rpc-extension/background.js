/**
 * Miruro Discord Rich Presence — Background relay.
 *
 * Chrome's Local Network Access policy blocks fetches made from public
 * pages (https://miruro.cx) to http://127.0.0.1 unless the user granted the
 * site a special permission — the request fails before it even reaches the
 * network. Requests whose initiator is the extension itself (like the ones
 * made from this service worker) are local-to-local and are never blocked,
 * so the content script hands the payload to this worker instead of
 * fetching directly.
 */
const BRIDGE_URL = 'http://127.0.0.1:3721/activity';

chrome.runtime.onMessage.addListener((msg, _sender, sendResponse) => {
  if (!msg || msg.type !== 'MIRURO_POST_ACTIVITY' || typeof msg.body !== 'string') return false;
  fetch(BRIDGE_URL, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: msg.body,
  })
    .then((res) => sendResponse({ ok: res.ok }))
    .catch(() => sendResponse({ ok: false }));
  return true; // keep the channel open for the async sendResponse
});
