/**
 * Miruro Discord Rich Presence — Content Script
 *
 * Runs in the top-level Miruro page only. It builds the complete Discord
 * activity for every page state:
 *   - /watch          -> anime title, episode line, cover, start & end
 *                        timestamps (Discord media line with elapsed and
 *                        remaining episode time)
 *   - /info (anime)   -> "browsing anime" screen with title + cover
 *   - /search         -> searching screen with the query
 *   - everything else -> "browsing Miruro" screen with the section name
 *                        (Home, Trending, Schedule, ...)
 *
 * The finished activity is POSTed as ONE request to the local tray app at
 * http://127.0.0.1:3721/activity — through the extension's background
 * service worker (background.js), because Chrome's Local Network Access
 * policy blocks fetches made from public pages to 127.0.0.1. The video
 * element lives in this same document (Miruro's player), but if a player is
 * embedded in a cross-origin iframe, iframe.js relays its video state to us
 * via postMessage instead.
 */
(function () {
  if (window !== window.top) return; // only the top frame drives the presence

  const BRIDGE_URL = 'http://127.0.0.1:3721/activity';
  // Hosted Miruro logo used for browsing screens. After pushing this repo to
  // your own GitHub, replace with:
  // https://cdn.jsdelivr.net/gh/<your-user>/<your-repo>@main/miruro-rpc-extension/icons/icon128.png
  const MIRURO_LOGO =
    'https://cdn.jsdelivr.net/gh/DulinNethmira/miruro-discord-rpc@main/assets/icon.png';
  // Fallback cover for watch pages (kept from the original design).
  const DEFAULT_LARGE_IMAGE =
    'https://s4.anilist.co/file/anilistcdn/media/anime/cover/large/bx813-ZhnFNOeCU5dQ.png';

  const TICK_MS = 2000; // regular re-evaluation (SPA changes, late video)
  const RESEND_MS = 20000; // force resend so a restarted bridge catches up
  const IFRAME_VIDEO_MAX_AGE_MS = 5000; // ignore stale embedded player data
  // A paused player cannot resume on its own — resuming fires a "play"
  // event, which refreshes iframeVideo immediately. So while a report says
  // "paused" it stays trustworthy far past IFRAME_VIDEO_MAX_AGE_MS (hidden
  // tabs throttle the player frame's heartbeat timers); without this the
  // "(Paused)" presence vanished a few seconds after pausing.
  const IFRAME_PAUSED_MAX_AGE_MS = 5 * 60 * 1000;

  let browseStartedAt = Date.now(); // elapsed-time anchor for browsing states
  let iframeVideo = null; // latest video state reported by an embedded frame
  let boundVideo = null; // <video> element in this document we listen to
  let lastPayloadKey = '';
  let lastSentAt = 0;

  /* ── Page detection ─────────────────────────────────────── */

  function getPageKind() {
    const path = document.location.pathname;
    if (path.startsWith('/watch')) return 'watch';
    if (path.startsWith('/info') || path.startsWith('/anime')) return 'info';
    if (path.startsWith('/search')) return 'search';
    return 'browse';
  }

  function browseSection(path) {
    if (path === '/' || path === '') return 'Home';
    if (path.startsWith('/trending')) return 'Trending';
    if (path.startsWith('/discover')) return 'Discover';
    if (path.startsWith('/schedule')) return 'Schedule';
    if (path.startsWith('/history')) return 'Watch History';
    if (path.startsWith('/bookmarks')) return 'Bookmarks';
    if (path.startsWith('/settings')) return 'Settings';
    return 'Exploring';
  }

  /* ── Metadata extraction ────────────────────────────────── */

  // Strip site noise: "Watch Dragon Ball Z Episode 12 - Miruro" -> "Dragon Ball Z"
  function cleanSeriesTitle(raw) {
    let clean = (raw || '').trim();
    // A leading site label ("Miruro.tv - Watch Dragon Ball Z") goes first, so
    // the "Watch …" strip below can see the real title.
    clean = clean.replace(/^Miruro(?:\.[a-z]{2,})\s*[-\u2013\u2014\u00b7|/]\s*/i, '').trim();
    clean = clean.replace(/\s*[-\u2013\u2014\u00b7|/]\s*Miruro(?:\.[a-z]{2,})?.*$/i, '').trim();
    clean = clean.replace(/^Watch(?:ing)?\s+/i, '').trim();
    clean = clean.replace(/\s+(?:[-\u2013\u2014\u00b7|]\s*)?(?:Episode|Ep\.?)\s*\d+.*$/i, '').trim();
    return clean;
  }

  function usableTitle(text) {
    const t = cleanSeriesTitle(text);
    if (!t || t.length < 2) return '';
    const lower = t.toLowerCase();
    // The service is only ever called "Miruro" in the presence: the bare
    // site name — with or without a domain suffix — is never a title.
    if (/^(?:www\.)?miruro(?:\.[a-z]{2,})?$/i.test(lower)) return '';
    if (lower.includes('free anime streaming') || lower.includes('stream sub & dub')) {
      return '';
    }
    return t.length > 128 ? t.slice(0, 125) + '...' : t;
  }

  // Episode-number-like text ("Episode 12", "12") is never a series title
  // and never an episode title.
  function looksLikeEpisodeNumber(t) {
    return /^(?:ep(?:isode)?\s*)?\d+$/i.test((t || '').trim());
  }

  function getAnimeTitle(preferDocumentTitle) {
    // 0. The anime details page's own title heading:
    //    <h1 id="anime-title" class="info-title ...">Josee, the Tiger and the Fish</h1>
    const detailH1 = document.querySelector('#anime-title, h1.info-title');
    const fromDetailH1 = detailH1 ? usableTitle(detailH1.textContent) : '';
    if (fromDetailH1) return fromDetailH1;

    // 1. Series link on the page (watch pages link back to the anime).
    //    Same-site links only: the AniList button points to
    //    anilist.co/anime/... which also matches a[href*="/anime/"] and
    //    was wrongly returned as the anime title.
    const seriesLink = Array.from(
      document.querySelectorAll('a[href*="/info/"], a[href*="/anime/"]')
    ).find((a) => {
      try {
        return new URL(a.href, document.location.href).host === document.location.host;
      } catch (_) {
        return false;
      }
    });
    const fromLink = seriesLink ? usableTitle(seriesLink.textContent) : '';
    if (fromLink) return fromLink;

    // On watch pages the h1 is the EPISODE title ("Global Training"), so
    // document.title ("Watch Dragon Ball Z Episode 12 - Miruro") is the
    // better series source there. On info pages the h1 is the anime itself.
    const fromTitle = usableTitle(document.title);
    const h1 = document.querySelector('h1');
    const fromH1 = h1 ? usableTitle(h1.textContent) : '';
    if (preferDocumentTitle) {
      if (fromTitle) return fromTitle;
      if (fromH1 && !looksLikeEpisodeNumber(fromH1)) return fromH1;
    } else {
      if (fromH1) return fromH1;
      if (fromTitle) return fromTitle;
    }
    return '';
  }

  function getEpisodeNumber() {
    const params = new URLSearchParams(document.location.search);
    const ep = params.get('ep') || params.get('episode');
    if (ep && /^\d+$/.test(ep)) return ep;

    const spans = Array.from(document.querySelectorAll('span'));
    const epSpan = spans.find((el) => /^Episode\s+\d+/i.test(el.textContent.trim()));
    if (epSpan) {
      const m = epSpan.textContent.trim().match(/\d+/);
      if (m) return m[0];
    }
    return '';
  }

  function getEpisodeTitle() {
    const h1 = document.querySelector('h1.line-clamp-2');
    if (h1) {
      const text = h1.textContent.trim();
      if (text && !looksLikeEpisodeNumber(text)) return text;
    }

    const activeCard = document.querySelector(
      '[class*="ring-primary"], [class*="bg-primary"], [aria-current="true"], [class*="active"]'
    );
    if (activeCard) {
      const titleEl = activeCard.querySelector(
        '[class*="font-bold"], [class*="font-semibold"], [class*="line-clamp"], h3, h4'
      );
      if (titleEl) {
        const text = titleEl.textContent.trim();
        if (text && !/^(?:ep(?:isode)?\s*)?\d+$/i.test(text)) return text;
      }
    }
    return '';
  }

  function getLargeImageUrl() {
    const anilistImg = document.querySelector('img[src*="anilist.co/file/anilistcdn/media/anime/cover/"]');
    if (anilistImg && anilistImg.getAttribute('src')) {
      return anilistImg.getAttribute('src').trim();
    }
    if (document.location.pathname.startsWith('/info') || document.location.pathname.startsWith('/anime')) {
      const poster = document.querySelector('[class*="poster"] img');
      if (poster && poster.getAttribute('src')) return poster.getAttribute('src').trim();
    }
    return '';
  }

  /* ── Video timing (the media line fix) ──────────────────── */

  // Finds a <video> anywhere in this document, including inside shadow roots.
  function findVideoElement(root) {
    const direct = root.querySelector('video');
    if (direct) return direct;
    for (const el of root.querySelectorAll('*')) {
      if (el.shadowRoot) {
        const found = findVideoElement(el.shadowRoot);
        if (found) return found;
      }
    }
    return null;
  }

  // HLS / MSE players can report duration = Infinity or 0. In that case the
  // seekable range end is the real episode length.
  function resolveDuration(video) {
    if (Number.isFinite(video.duration) && video.duration > 0) return video.duration;
    try {
      const seekable = video.seekable;
      if (seekable && seekable.length > 0) {
        const end = seekable.end(seekable.length - 1);
        if (Number.isFinite(end) && end > 0) return end;
      }
    } catch (_) {}
    return 0;
  }

  function readTiming(video) {
    const duration = resolveDuration(video);
    if (!(duration > 0)) return null;
    const currentTime = Math.min(Math.max(video.currentTime || 0, 0), duration);
    return {
      currentTime,
      duration,
      paused: !!(video.paused || video.ended)
    };
  }

  // Direct <video> in this document wins; otherwise the freshest state
  // reported by an embedded player frame (iframe.js). A stale report that
  // said "paused" is still honored (a paused player cannot un-pause without
  // a "play" event, which refreshes the report) — otherwise the "(Paused)"
  // indicator disappeared seconds after pausing even though the player was
  // still paused.
  function getVideoTiming() {
    const video = findVideoElement(document);
    const direct = video ? readTiming(video) : null;
    if (direct) return direct;
    if (iframeVideo) {
      const age = Date.now() - iframeVideo.at;
      if (age <= IFRAME_VIDEO_MAX_AGE_MS) {
        return { currentTime: iframeVideo.currentTime, duration: iframeVideo.duration, paused: iframeVideo.paused };
      }
      if (iframeVideo.paused && age <= IFRAME_PAUSED_MAX_AGE_MS) {
        return { currentTime: iframeVideo.currentTime, duration: iframeVideo.duration, paused: true };
      }
    }
    return null;
  }

  /* ── Activity building (your original episode design, kept) ── */

  function buildActivity() {
    const kind = getPageKind();
    const path = document.location.pathname;

    /* Watch page: the episode design + timestamps for the media line */
    if (kind === 'watch') {
      const animeName = getAnimeTitle(true); // watch-page h1 is the episode title
      const episodeNumber = getEpisodeNumber();
      const episodeTitle = getEpisodeTitle();
      if (!animeName && !episodeNumber && !episodeTitle) return { clear: true };

      const timing = getVideoTiming();
      const paused = !!(timing && timing.paused);

      let state =
        episodeNumber && episodeTitle
          ? `Episode ${episodeNumber}: ${episodeTitle}`
          : episodeNumber
            ? `Episode ${episodeNumber}`
            : episodeTitle || 'Watching Episode';
      if (paused) state += ' (Paused)';

      const payload = {
        clear: false,
        type: 3, // Watching
        details: animeName || 'Miruro',
        state,
        largeImageKey: getLargeImageUrl() || DEFAULT_LARGE_IMAGE,
        largeImageText: animeName || 'Miruro',
        statusDisplayType: 2 // member list shows the anime name
      };

      if (timing && !paused) {
        // Anchors, not clocks: both stay constant while playing, so Discord's
        // media line renders elapsed AND remaining time correctly.
        const now = Date.now();
        payload.startTimestamp = Math.round(now - timing.currentTime * 1000);
        payload.endTimestamp = Math.round(now + (timing.duration - timing.currentTime) * 1000);
      }
      return payload;
    }

    /* Anime details page: "browsing anime" screen */
    if (kind === 'info') {
      const animeName = getAnimeTitle(false); // prefers #anime-title, then same-site links
      return {
        clear: false,
        type: 0, // Playing (browsing)
        details: animeName || 'Miruro',
        state: 'Browsing Anime Details',
        largeImageKey: getLargeImageUrl() || MIRURO_LOGO,
        largeImageText: animeName || 'Miruro',
        startTimestamp: browseStartedAt
      };
    }

    /* Search page */
    if (kind === 'search') {
      const params = new URLSearchParams(document.location.search);
      const query = params.get('q') || params.get('query') || '';
      return {
        clear: false,
        type: 0,
        details: 'Searching Miruro',
        state: query ? `"${query}"` : 'Browsing search',
        largeImageKey: MIRURO_LOGO,
        largeImageText: 'Miruro',
        startTimestamp: browseStartedAt
      };
    }

    /* Homepage & the rest: "browsing Miruro" screen */
    if (path === '/' || path === '') {
      return {
        clear: false,
        type: 0,
        details: 'Browsing Homepage',
        state: 'Home',
        largeImageKey: MIRURO_LOGO,
        largeImageText: 'Miruro',
        startTimestamp: browseStartedAt
      };
    }

    return {
      clear: false,
      type: 0,
      details: 'Browsing Miruro',
      state: browseSection(path),
      largeImageKey: MIRURO_LOGO,
      largeImageText: 'Miruro',
      startTimestamp: browseStartedAt
    };
  }

  /* ── Sending ─────────────────────────────────────────────── */

  let bridgeOk = null; // last known bridge state (logged on change only)

  function noteBridge(ok) {
    if (bridgeOk === ok) return;
    bridgeOk = ok;
    if (ok) console.info('[Miruro RPC] Connected to the Miruro RPC app.');
    else
      console.warn(
        '[Miruro RPC] Cannot reach the Miruro RPC app (127.0.0.1:3721). ' +
          'Start MiruroRPC.exe, and make sure this extension folder is the current one (chrome://extensions → reload).'
      );
  }

  // The POST is made by the background service worker (background.js):
  // fetches from a public page to 127.0.0.1 are blocked by Chrome's Local
  // Network Access policy, but requests initiated by the extension itself
  // are local-to-local and always allowed. Falls back to a direct fetch
  // only when messaging fails (e.g. an outdated extension folder without
  // background.js is loaded).
  async function sendToBridge(body) {
    try {
      const res = await chrome.runtime.sendMessage({ type: 'MIRURO_POST_ACTIVITY', body });
      noteBridge(!!(res && res.ok));
    } catch (_) {
      try {
        await fetch(BRIDGE_URL, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body,
        });
        noteBridge(true);
      } catch (_) {
        noteBridge(false);
      }
    }
  }

  async function pushActivity(force) {
    const payload = buildActivity();
    const key = JSON.stringify(payload);
    const now = Date.now();
    if (!force && key === lastPayloadKey && now - lastSentAt < RESEND_MS) return;
    lastPayloadKey = key;
    lastSentAt = now;
    await sendToBridge(key);
  }

  /* ── Direct <video> listeners (instant play/pause/seek sync) ── */

  function bindVideo(video) {
    if (!video || video === boundVideo) return;
    if (boundVideo) {
      for (const evt of ['play', 'pause', 'seeked', 'loadedmetadata', 'ratechange']) {
        boundVideo.removeEventListener(evt, onVideoEvent);
      }
    }
    boundVideo = video;
    for (const evt of ['play', 'pause', 'seeked', 'loadedmetadata', 'ratechange']) {
      video.addEventListener(evt, onVideoEvent);
    }
  }

  function onVideoEvent() {
    pushActivity(true);
  }

  /* ── Embedded player (iframe.js) video state ────────────── */

  window.addEventListener('message', (event) => {
    const msg = event.data;
    if (msg && msg.type === 'MIRURO_VIDEO_STATE' && msg.data) {
      iframeVideo = {
        currentTime: msg.data.currentTime || 0,
        duration: msg.data.duration || 0,
        paused: !!msg.data.paused,
        at: Date.now()
      };
      pushActivity(false);
    }
  });

  /* ── SPA navigation tracking ─────────────────────────────── */

  let lastHref = document.location.href;
  let lastTitle = document.title;

  function onNavigation() {
    if (document.location.href === lastHref) return;
    lastHref = document.location.href;
    lastTitle = document.title;
    browseStartedAt = Date.now();
    lastPayloadKey = ''; // force send on navigation
    pushActivity(true);
  }

  const originalPushState = history.pushState;
  history.pushState = function (...args) {
    const res = originalPushState.apply(this, args);
    onNavigation();
    return res;
  };
  const originalReplaceState = history.replaceState;
  history.replaceState = function (...args) {
    const res = originalReplaceState.apply(this, args);
    onNavigation();
    return res;
  };
  window.addEventListener('popstate', onNavigation);

  const domTarget = document.body || document.documentElement;
  if (domTarget) {
    const domObserver = new MutationObserver(() => {
      const video = findVideoElement(document);
      if (video) bindVideo(video);
      if (document.location.href !== lastHref || document.title !== lastTitle) {
        onNavigation();
      }
    });
    domObserver.observe(domTarget, { childList: true, subtree: true, characterData: true });
  }

  // Clear the presence when the tab is closed / navigated away. Sent through
  // the background relay (a page-context beacon to 127.0.0.1 would be
  // blocked by Chrome's Local Network Access policy); the sendBeacon is only
  // a fallback for when messaging is unavailable.
  window.addEventListener('beforeunload', () => {
    const clear = JSON.stringify({ clear: true });
    try {
      chrome.runtime.sendMessage({ type: 'MIRURO_POST_ACTIVITY', body: clear });
    } catch (_) {
      // text/plain is a CORS-safelisted type, so the beacon needs no preflight.
      try {
        navigator.sendBeacon(BRIDGE_URL, new Blob([clear], { type: 'text/plain' }));
      } catch (_) {}
    }
  });

  /* ── Main loop ──────────────────────────────────────────── */

  setInterval(() => {
    const video = findVideoElement(document);
    if (video) bindVideo(video);
    pushActivity(false);
  }, TICK_MS);

  bindVideo(findVideoElement(document));
  pushActivity(true);
})();
