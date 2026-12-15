/**
 * Miruro Discord Rich Presence — Embedded Player Bridge
 *
 * Injected into every frame (all_frames) on every site. When a <video> lives
 * inside an embedded cross-origin player iframe that the Miruro page script
 * cannot reach, this script reports the player state (currentTime, duration,
 * paused) up to the top frame via postMessage. content.js combines it with
 * the page metadata and forwards the full activity to the local tray app.
 *
 * duration = Infinity or 0 happens on HLS/MSE streams; the seekable range end
 * is used as the real episode length in that case.
 */
(function () {
  if (window === window.top) return; // the top frame is handled by content.js

  let boundVideo = null;
  let syncInterval = null;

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

  function report() {
    const video = findVideoElement(document);
    if (!video) return;

    const duration = resolveDuration(video);
    if (!(duration > 0)) return;

    const data = {
      currentTime: Math.min(Math.max(video.currentTime || 0, 0), duration),
      duration,
      paused: !!(video.paused || video.ended)
    };

    // Live position sync while playing — and a heartbeat while paused: the
    // top frame drops reports older than a few seconds, so going silent on
    // pause made the "(Paused)" presence vanish there even though the
    // player was still paused.
    if (!syncInterval) {
      syncInterval = setInterval(report, 1000);
    }

    const message = { type: 'MIRURO_VIDEO_STATE', data };
    try {
      window.parent.postMessage(message, '*');
      if (window.top !== window.parent) window.top.postMessage(message, '*');
    } catch (_) {}
  }

  function bindVideo(video) {
    if (!video || video === boundVideo) return;
    if (boundVideo) {
      for (const evt of ['play', 'pause', 'seeked', 'loadedmetadata', 'ratechange']) {
        boundVideo.removeEventListener(evt, report);
      }
    }
    boundVideo = video;
    for (const evt of ['play', 'pause', 'seeked', 'loadedmetadata', 'ratechange']) {
      video.addEventListener(evt, report);
    }
    report();
  }

  function checkAndBind() {
    const video = findVideoElement(document);
    if (video) bindVideo(video);
  }

  checkAndBind();

  // Players are mounted dynamically — keep watching for a <video>.
  const target = document.body || document.documentElement;
  if (target) {
    new MutationObserver(checkAndBind).observe(target, { childList: true, subtree: true });
  } else {
    document.addEventListener('DOMContentLoaded', checkAndBind);
  }
})();
