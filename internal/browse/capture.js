// ocode browse capture script — dependency-free, injected into every local
// HTML document (local mode only). Runs first in <head> so it wraps console/fetch before page
// code loads. All telemetry is posted to the SPA origin ONLY (never "*").
// Chrome (external) mode does not use this script; it receives console/network
// via CDP.
//
// Coverage honesty: this reroutes URLs that flow through fetch/XHR/WebSocket,
// the constructors we can wrap, and runtime-injected <script>/<link> elements
// (webpack/Next.js lazy chunks — hooked via the src/href property setters).
// It CANNOT reach:
//   - requests issued from a Web Worker / Service Worker (separate global;
//     Service Workers are blocked at the proxy in Part 06 anyway),
//   - URLs already baked into <img>/<script> markup (those are rewritten
//     server-side in Part 04),
//   - native module `import()` of a literal absolute URL in some engines.
// Such requests will fail against the browse origin and surface as a network
// error in the console — visible, not silent.
(function () {
  "use strict";
  // Intrinsics saved before any page script runs. The private login channel
  // uses these, never the page-reachable originals: page script shares this
  // window and can replace MessagePort.prototype.postMessage or the MessageEvent
  // getters after bootstrap.
  var reflectApply = Reflect.apply;
  var portPost = MessagePort.prototype.postMessage;
  var eventStop = Event.prototype.stopImmediatePropagation;
  var URLCtor = URL;
  function msgGetter(name) { return Object.getOwnPropertyDescriptor(MessageEvent.prototype, name).get; }
  var getData = msgGetter("data");
  var getOrigin = msgGetter("origin");
  var getSource = msgGetter("source");
  var getPorts = msgGetter("ports");
  var cfg = window.__OCODE_BROWSE__ || {};
  var stateKey = cfg.stateKey || "";
  var spaOrigin = cfg.spaOrigin || "";
  if (!spaOrigin) return; // nothing to report to; do not touch the page.

  // This script tag's own URL, so the lazily-loaded capture library resolves
  // through the SAME mount prefix (a remote project's browse origin is served
  // under a path, not at the origin root).
  var scriptSrc = (document.currentScript && document.currentScript.src) || "";
  // Root mode: the document is served from its own per-tab origin, mounted at
  // the upstream root, so location.pathname IS the upstream path and there is
  // no /b/ route. The server sets rootMode and the bound scheme/host only for
  // that origin (tab_origin.go); prefix mode leaves them unset.
  var rootMode = cfg.rootMode === true;
  var upScheme = String(cfg.scheme || "");
  var upHost = String(cfg.host || "");
  // The site this document was SERVED for, read once at bootstrap from the route
  // the server actually routed. Later location changes (a page's pushState to
  // another site's /b/ route) never move it: fills and captured logins use this,
  // not the live location. "" when the served route is unknown.
  var bootSite = originOf(originalURL());
  // sameUpstream reports whether a URL's scheme and host are the bound upstream.
  function sameUpstream(scheme, host) {
    return scheme === upScheme && host.toLowerCase() === upHost.toLowerCase();
  }

  function post(msg) {
    msg.stateKey = stateKey;
    try {
      window.parent.postMessage(msg, spaOrigin);
    } catch (e) {
      // Parent gone or origin mismatch: nothing we can do, don't loop.
      // intentionally not logged: parent unreachability is benign teardown noise
    }
  }

  // The origin may be mounted under a path prefix (a remote project's browse
  // origin is reached through the proxy at "/api/remote/<host>/browse"). The
  // "/b/..." route tree then starts at that prefix, not at the origin root, so
  // every anchor below is derived RELATIVE to the prefix.
  //
  // The stateKey is known (injected in __OCODE_BROWSE__), so the "/b/" marker
  // is located by its exact position rather than by a greedy regex: the
  // document path is {prefix}/b/{stateKey}/...
  // The server writes the stateKey into the path unencoded (rewrite.go), so the
  // pathname carries it raw (e.g. "side:chat:abc"). Encoding it here would make
  // the already-routed check and the marker lookup miss, double-wrapping URLs.
  function mountBase() {
    if (rootMode) return "";
    var marker = "/b/" + stateKey;
    var i = location.pathname.indexOf(marker);
    if (i === -1) {
      // Fall back to the last "/b/<something>" segment.
      var m = location.pathname.match(/^(.*?)\/b\/[^/]+/);
      return m ? m[1] : "";
    }
    return location.pathname.slice(0, i);
  }

  // --- /b/ base of the current document, e.g. "/b/tab:abc" ---
  function browseBase() {
    // Root mode has no /b/ route: the origin root is the route.
    if (rootMode) return "";
    // location.pathname === {prefix}/b/{stateKey}/{scheme}/{host}/{path...}
    return mountBase() + "/b/" + stateKey;
  }

  // Full route prefix of the current document, e.g. "/b/tab:abc/http/localhost:3000".
  // Root-relative ("/x") URLs must be re-prefixed with this, because the
  // browser would otherwise resolve them against the browse origin ROOT and
  // drop out of the stateless route.
  function routeBase() {
    if (rootMode) return "";
    // {prefix}/b/{stateKey}/{scheme}/{host}
    var rest = location.pathname.slice(mountBase().length);
    var m = rest.match(/^(\/b\/[^/]+\/[^/]+\/[^/]+)/);
    return m ? mountBase() + m[1] : browseBase();
  }

  // Root mode: a root-relative URL already resolves on the bound upstream. A
  // same-upstream absolute URL needs only its path. Any other upstream goes
  // through the reserved /__ocode/b/{scheme}/{host} route on this origin, where
  // the proxy applies the SSRF guard, the local-mode gate and the cookie jar. A
  // URL already on this origin is the proxy itself and is returned as-is.
  function rerouteRoot(raw, rootRel) {
    if (rootRel) return raw;
    var u;
    try { u = new URL(raw); } catch (e) { return raw; }
    if (u.origin === location.origin) return raw;
    var scheme = u.protocol.replace(":", "");
    if (sameUpstream(scheme, u.host)) return location.origin + u.pathname + u.search + u.hash;
    return location.origin + "/__ocode/b/" + scheme + "/" + u.host + u.pathname + u.search + u.hash;
  }

  // Map an absolute or root-relative URL to /b/{stateKey}/{scheme}/{host}/{path...}.
  // Returns the input unchanged for bare-relative URLs (they already resolve
  // under the current /b/ route). Protocol-relative "//host/..." is completed
  // with the page protocol. (ws:/wss: are mapped onto the http/https route
  // scheme by the WebSocket wrapper below.)
  function reroute(raw) {
    if (typeof raw !== "string") {
      try { raw = String(raw); } catch (e) { return raw; }
    }
    if (/^\/\//.test(raw)) raw = (location.protocol === "https:" ? "https:" : "http:") + raw; // protocol-relative
    var rootRel = /^\/(?!\/)/.test(raw);
    if (!rootRel && !/^https?:\/\//i.test(raw)) return raw; // bare relative — leave as-is.
    if (rootMode) return rerouteRoot(raw, rootRel);
    var base = browseBase();
    if (raw.indexOf(location.origin + base + "/") === 0) return raw;
    if (rootRel) {
      return location.origin + routeBase() + raw;
    }
    var u;
    try { u = new URL(raw); } catch (e) { return raw; }
    var scheme = u.protocol.replace(":", "");
    return location.origin + base + "/" + scheme + "/" + u.host + u.pathname + u.search + u.hash;
  }

  // --- console.* ---
  // The page's own console.debug, saved before the wrapper below replaces it.
  // ocode's own diagnostics go here: through the wrapper they would show in the
  // user's DevConsole as if the page had logged them.
  var origDebug = console.debug ? console.debug.bind(console) : function () {};
  var levels = ["log", "info", "warn", "error", "debug"];
  levels.forEach(function (lvl) {
    var orig = console[lvl] ? console[lvl].bind(console) : function () {};
    console[lvl] = function () {
      var args = [];
      for (var i = 0; i < arguments.length; i++) {
        var a = arguments[i];
        try {
          // An Error or DOMException has no own enumerable fields, so
          // JSON.stringify renders it "{}" and the DevConsole loses the only
          // useful part. DOMException is not always an Error subclass.
          if (a instanceof Error || (typeof DOMException !== "undefined" && a instanceof DOMException)) {
            args.push(a.name + ": " + a.message);
          } else {
            args.push(typeof a === "object" ? JSON.stringify(a) : String(a));
          }
        } catch (e) {
          args.push(String(a));
        }
      }
      post({ type: "ocode:browse:console", level: lvl, args: args, ts: Date.now() });
      orig.apply(null, arguments);
    };
  });

  window.addEventListener("error", function (ev) {
    post({
      type: "ocode:browse:console",
      level: "error",
      args: [String(ev.message || ev.error || "error"), (ev.filename || "") + ":" + (ev.lineno || 0)],
      ts: Date.now(),
    });
  });
  window.addEventListener("unhandledrejection", function (ev) {
    var reason = ev && ev.reason;
    post({
      type: "ocode:browse:console",
      level: "error",
      args: ["Unhandled rejection: " + (reason && reason.message ? reason.message : String(reason))],
      ts: Date.now(),
    });
  });

  // --- fetch ---
  // Local-mode network capture: a page's own JS can read headers and bodies
  // only for same-origin ("basic") and CORS-enabled ("cors") responses. An
  // opaque cross-origin response still EXPANDS with method/url/status/timing,
  // but honestly reports "No headers available" rather than inventing any.
  var seq = 0;
  function localId() { return "local-" + Date.now() + "-" + (++seq); }
  var MAX_BODY = 256 * 1024;
  // Request bodies are capped tighter than responses, matching the CDP path
  // (maxPostDataLen). A page can send an arbitrarily large body.
  var MAX_POST_DATA = 64 * 1024;
  // Same bounds the CDP path applies (target.go redactHeaders): local mode must
  // not display credentials the Chrome path hides, and a page can supply an
  // unbounded header map.
  var HEADER_CAP = 20;
  var HEADER_VALUE_MAX = 200;
  var SENSITIVE_HEADER_PREFIXES = ["authorization", "proxy-authorization", "cookie", "set-cookie", "x-api-key", "x-auth-token", "x-csrf-token"];
  function redactHeader(name, value) {
    var lk = String(name).toLowerCase();
    for (var i = 0; i < SENSITIVE_HEADER_PREFIXES.length; i++) {
      var p = SENSITIVE_HEADER_PREFIXES[i];
      if (lk === p || lk.indexOf(p + "-") === 0) return "[redacted]";
    }
    var v = String(value == null ? "" : value);
    return v.length > HEADER_VALUE_MAX ? v.slice(0, HEADER_VALUE_MAX) + "…" : v;
  }
  function putHeader(out, name, value, count) {
    if (count.n >= HEADER_CAP) return;
    out[String(name)] = redactHeader(name, value);
    count.n++;
  }
  function headersToObj(h) {
    if (!h) return undefined;
    var out = {};
    var count = { n: 0 };
    try {
      // fetch accepts a [name, value] pair list, whose forEach hands over the
      // pair as the value, so pairs are unpacked before the Headers-like path.
      if (Array.isArray(h)) { h.forEach(function (pair) { putHeader(out, pair[0], pair[1], count); }); }
      else if (typeof h.forEach === "function") { h.forEach(function (v, k) { putHeader(out, k, v, count); }); }
      else if (typeof h === "object") { for (var k in h) { if (Object.prototype.hasOwnProperty.call(h, k)) putHeader(out, k, h[k], count); } }
    } catch (e) {
      origDebug("ocode capture: could not read request headers", e);
      return undefined;
    }
    return Object.keys(out).length ? out : undefined;
  }
  function parseXHRHeaders(raw) {
    if (!raw) return undefined;
    var out = {};
    var count = { n: 0 };
    String(raw).split(/\r?\n/).forEach(function (line) {
      var i = line.indexOf(":");
      if (i > 0) putHeader(out, line.slice(0, i).trim(), line.slice(i + 1).trim(), count);
    });
    return Object.keys(out).length ? out : undefined;
  }
  function capBody(s) {
    s = String(s == null ? "" : s);
    return s.length > MAX_BODY ? { body: s.slice(0, MAX_BODY), truncated: true } : { body: s, truncated: false };
  }
  // Display text for a request body. JSON.stringify turns URLSearchParams,
  // FormData, Blob and ArrayBuffer into "{}", so each binary-ish body gets an
  // honest placeholder instead; anything else keeps the JSON.stringify path.
  function bodyText(b) {
    if (typeof b === "string") return b;
    if (typeof URLSearchParams !== "undefined" && b instanceof URLSearchParams) return b.toString();
    if (typeof FormData !== "undefined" && b instanceof FormData) {
      var parts = [];
      b.forEach(function (v, k) {
        parts.push(String(k) + "=" + (typeof File !== "undefined" && v instanceof File ? "[File " + v.name + " " + v.size + "]" : String(v)));
      });
      return parts.join("&");
    }
    if (typeof Blob !== "undefined" && b instanceof Blob) return "[Blob " + b.type + " " + b.size + "]";
    if (b instanceof ArrayBuffer) return "[binary " + b.byteLength + " bytes]";
    if (ArrayBuffer.isView(b)) return "[binary " + b.byteLength + " bytes]";
    if (typeof ReadableStream !== "undefined" && b instanceof ReadableStream) return "[stream]";
    return JSON.stringify(b);
  }
  // application/x-www-form-urlencoded, as URLSearchParams serialises it: space
  // becomes "+", and the marks encodeURIComponent leaves bare (!'()~) are escaped.
  function formEncode(v) {
    return encodeURIComponent(v)
      .replace(/[!'()~]/g, function (c) { return "%" + c.charCodeAt(0).toString(16).toUpperCase(); })
      .replace(/%20/g, "+");
  }

  // Every value of a password input in the document, in the spellings a request
  // body may carry it in (raw, percent-encoded, form-encoded, JSON-escaped), is
  // replaced before a body is recorded: the recorded telemetry is readable by
  // the agent, so a typed password must never reach it. Values under 4
  // characters are skipped; they would mangle unrelated text far more often
  // than they hide a secret.
  // Every element matching selector in the document and in every open shadow
  // root beneath it. A document query stops at a shadow boundary, so a password
  // field inside a shadow root would otherwise be missed by redaction.
  function queryDeep(selector) {
    var out = [];
    (function walk(root) {
      var found = root.querySelectorAll(selector);
      for (var i = 0; i < found.length; i++) out.push(found[i]);
      var hosts = root.querySelectorAll("*");
      for (var j = 0; j < hosts.length; j++) {
        if (hosts[j].shadowRoot) walk(hosts[j].shadowRoot);
      }
    })(document);
    return out;
  }

  // The element an event came from: e.target is retargeted to a shadow host,
  // composedPath()[0] is the input inside an open shadow root.
  function eventTarget(e) {
    var path = typeof e.composedPath === "function" ? e.composedPath() : null;
    return path && path.length ? path[0] : e.target;
  }

  // The focused element, looking into open shadow roots.
  function deepActiveElement() {
    var a = document.activeElement;
    while (a && a.shadowRoot && a.shadowRoot.activeElement) a = a.shadowRoot.activeElement;
    return a;
  }

  function redactPasswordValues(s) {
    var inputs = queryDeep('input[type="password"]');
    for (var i = 0; i < inputs.length; i++) {
      var v = String(inputs[i].value || "");
      if (v.length < 4) continue;
      var spellings = [v, encodeURIComponent(v), formEncode(v), JSON.stringify(v).slice(1, -1)];
      for (var j = 0; j < spellings.length; j++) s = s.split(spellings[j]).join("[redacted]");
    }
    return s;
  }

  // Request body text, capped. `what` names the request in the debug line. A
  // body the renderer cannot stringify (a circular object, a BigInt) leaves the
  // row without a request body, which the row already shows as absent. Every
  // postData path goes through here, so redaction is applied once, before the
  // cap, and a failure drops the body rather than recording it unredacted.
  function requestBodyText(b, what) {
    if (b == null) return undefined;
    try { return redactPasswordValues(bodyText(b)).slice(0, MAX_POST_DATA); } catch (e) {
      origDebug("ocode capture: could not render the request body of " + what, e);
      return undefined;
    }
  }
  function postDataOf(init, input, what) {
    // `init.body` wins (it is what fetch sends); a Request's own body is the
    // fallback. An empty-string body is a real body — never treat it as absent.
    var b;
    if (init && init.body != null) b = init.body;
    else if (input && typeof input === "object" && input.body != null) b = input.body;
    return requestBodyText(b, what);
  }
  function reqHeadersOf(init, input) {
    return headersToObj((init && init.headers) || (input && input.headers));
  }
  // Only decode a body we may actually show as text. Cloning a multi-megabyte
  // image into a string costs the page real memory for a row nobody can read.
  function isTextualType(ct) {
    var t = String(ct || "").toLowerCase();
    if (!t) return false;
    return /^text\//.test(t) || /^application\/(json|xml|javascript|ecmascript|x-www-form-urlencoded|graphql|typescript)\b/.test(t) || /\+json\b/.test(t) || /\+xml\b/.test(t);
  }
  // Types that never end on their own. Their stream is never teed: a page's
  // branch of a tee buffers whatever the clone branch pulled, and a stream that
  // does not end has no point at which that buffer stops growing.
  var STREAMING_TYPE = /^(text\/event-stream|multipart\/x-mixed-replace|application\/(x-ndjson|ndjson|x-jsonlines|jsonl|stream\+json|grpc|grpc-web))\b/;
  // Size for the row's Size column. A proxied same-origin response exposes
  // content-length; an opaque or chunked one does not, so the cell stays "—"
  // rather than guessing from a decoded body length the row cannot know yet.
  function headerSize(getHeader) {
    var cl = getHeader("content-length");
    if (cl != null && /^\d+$/.test(String(cl).trim())) return Number(cl);
    return undefined;
  }
  function responseSize(res) {
    return headerSize(function (n) { return res.headers.get(n); });
  }
  // A textual, non-streaming response body is captured whether or not it has a
  // content-length. The length only chooses how the body is read (captureBody).
  function capturesBody(ct) {
    var t = String(ct || "").toLowerCase();
    if (STREAMING_TYPE.test(t)) return false;
    return !t || isTextualType(t);
  }
  // Reads a chunked body until it passes the cap. The reader stops as soon as
  // the decoded text exceeds MAX_BODY (one chunk past the cap at most) and
  // cancels the clone branch, so nothing beyond the cap is pulled. capBody then
  // marks the body truncated, which is exact: the text really exceeds the cap.
  function readCapped(body) {
    var reader = body.getReader();
    var dec = new TextDecoder();
    var text = "";
    function step() {
      return reader.read().then(function (r) {
        if (r.done) return capBody(text + dec.decode());
        text += dec.decode(r.value, { stream: true });
        if (text.length <= MAX_BODY) return step();
        reader.cancel().then(null, function () {
          // intentionally not logged: the body is already capped; a cancel that
          // rejects only means the stream had already errored
        });
        return capBody(text);
      });
    }
    return step();
  }
  // Captures a response body. Every length takes the readCapped path: a
  // clone().text() read of a finite body would buffer the whole body (the page's
  // own tee branch holds the same bytes) before the cap could apply. The row is
  // already posted; this resolves later and posts the body under the same
  // requestId. A bodiless response (204/304) has a null clone body and nothing
  // to capture.
  function captureBody(res, id, what) {
    var copy = res.clone();
    if (!copy.body) return;
    readCapped(copy.body).then(function (c) {
      post({ type: "ocode:browse:networkbody", requestId: id, responseBody: c.body, responseBodyTruncated: c.truncated });
    }, function (err) {
      // intentionally not logged: a page-cancelled read ends in AbortError, the
      // same expected end as an aborted re-fetch; every other read error logs.
      if (!err || err.name !== "AbortError") origDebug("ocode capture: could not read the response body of " + what, err);
    });
  }

  // Re-fetch a same-origin resource the wrappers never saw. Native script and
  // stylesheet loads bypass fetch/XHR, so their only signal is the
  // PerformanceObserver timing entry, which carries no body. Re-fetch once,
  // same-origin, cache-first, and post the body under this row's requestId so
  // DevConsole matches it to the row.
  //
  // Skips anything already on the /b/ browse-proxy route (browseBase()): those
  // requests already flow through the proxy, and re-fetching them double-hops.
  // Uses the native fetch captured before wrapping (origFetch), so the re-fetch
  // itself is not captured as a network row. Its own Resource Timing entry is
  // consumed by the wrapper record opened when the re-fetch STARTS, so it is not
  // posted as a duplicate row.
  //
  // At most REFETCH_MAX_INFLIGHT re-fetches run at once, so a page with hundreds
  // of modules cannot take the proxy's per-tab connection slots from the page's
  // own requests. The rest wait in a queue capped at REFETCH_MAX_QUEUED; beyond
  // that the oldest pending job is dropped.
  var REFETCH_MAX_INFLIGHT = 4;
  var REFETCH_MAX_QUEUED = 500;
  // One deadline for the whole job, headers and body read together.
  var REFETCH_TIMEOUT_MS = 5000;
  var refetching = new Set(); // URLs queued or in flight
  var refetchQueue = [];
  var refetchInFlight = 0;
  // Only script and link loads are re-fetched, plus "css": the initiator of
  // anything a stylesheet references (url() backgrounds, @font-face, @import).
  // "css" therefore also covers a CSS-loaded image or font, which is re-issued
  // and then cancelled by the content-type gate. Markup-level img, iframe,
  // media and font loads are excluded: re-issuing them would double-count
  // tracking pixels or consume a one-time URL in an iframe. fetch,
  // xmlhttprequest, beacon and eventsource are already captured by the
  // wrappers, and re-issuing them duplicates traffic.
  var REFETCH_INITIATOR_TYPES = /^(script|link|css)$/;
  // statusUnknown: the timing entry withheld responseStatus (WebKit), so the
  // re-fetch's response status is the only status this row will ever get.
  function maybeRefetchBody(requestId, url, initiatorType, statusUnknown) {
    if (!REFETCH_INITIATOR_TYPES.test(initiatorType || "")) return;
    var base = browseBase();
    var u;
    try { u = new URL(url); } catch (e) { return; }
    if (u.origin !== location.origin) return; // cross-origin: body is opaque, can't read it
    if (base && url.indexOf(location.origin + base + "/") === 0) return; // proxied URL: skip
    if (refetching.has(url)) return;
    refetching.add(url);
    refetchQueue.push({ requestId: requestId, url: url, statusUnknown: !!statusUnknown });
    while (refetchQueue.length > REFETCH_MAX_QUEUED) refetching.delete(refetchQueue.shift().url);
    pumpRefetch();
  }
  function pumpRefetch() {
    while (refetchInFlight < REFETCH_MAX_INFLIGHT && refetchQueue.length) {
      startRefetch(refetchQueue.shift());
    }
  }
  // Drops an unread response body so its connection is released. Guarded for
  // engines that expose no body stream.
  function cancelBody(res) {
    if (res && res.body && typeof res.body.cancel === "function") {
      res.body.cancel().then(null, function () {
        // intentionally not logged: a cancel that rejects means the stream
        // had already errored, so there is nothing left to release.
      });
    }
  }
  function startRefetch(job) {
    refetchInFlight++;
    var rec = beginWrapped(job.url, job.url);
    var controller = new AbortController();
    var settled = false;
    // Runs once per job, from whichever path finishes first: releases the slot,
    // closes the wrapper record and starts the next queued job.
    function settle() {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      endWrapped(rec);
      refetching.delete(job.url);
      refetchInFlight--;
      pumpRefetch();
    }
    // The deadline also settles, so a slot is released even if neither the
    // headers nor the body path ever runs to completion. abort() errors a body
    // read that is still pending in the browser.
    var timer = setTimeout(function () {
      controller.abort();
      settle();
    }, REFETCH_TIMEOUT_MS);
    var p;
    try {
      p = origFetch(job.url, { credentials: "same-origin", cache: "force-cache", signal: controller.signal });
    } catch (e) {
      settle();
      return;
    }
    p.then(
      function (res) {
        var c = res.headers.get("content-type") || "";
        var readable = (res.type === "basic" || res.type === "cors" || res.type === "default") && capturesBody(c) && !!res.body;
        // The response status fills a row whose timing entry withheld it. Only
        // a numeric status is sent, and only for a job flagged statusUnknown.
        var status = job.statusUnknown && typeof res.status === "number" ? res.status : undefined;
        if (!readable) {
          // Headers only: nothing will be read, so release the connection now.
          // The status still goes out (body-less) so the row is not left at 0.
          cancelBody(res);
          if (status !== undefined) post({ type: "ocode:browse:networkbody", requestId: job.requestId, status: status });
          settle();
          return;
        }
        // Read the body directly, not through clone(): nothing else reads this
        // response, and a clone's unread branch would buffer what it pulls.
        // readCapped cancels the stream once the body passes the cap.
        readCapped(res.body).then(
          function (cap) {
            var msg = { type: "ocode:browse:networkbody", requestId: job.requestId, responseBody: cap.body, responseBodyTruncated: cap.truncated };
            if (status !== undefined) msg.status = status;
            post(msg);
            settle();
          },
          function (err) {
            // intentionally not logged: the deadline's own abort ends an
            // optional capture; the row stays body-less.
            if (!controller.signal.aborted) origDebug("ocode capture: could not read the re-fetched body of " + job.url, err);
            settle();
          }
        );
      },
      function () {
        // intentionally not logged: a failed re-fetch leaves the row body-less,
        // which is benign; capture must not break the page.
        settle();
      }
    );
  }

  // Dedup: fetch/XHR wrappers report the same request Resource Timing does, so a
  // Resource Timing entry is skipped when a wrapper request matches it. Each
  // wrapper call is one record, kept while the request is in flight and for
  // WRAP_GRACE_MS after it completes (the timing entry is queued at response
  // end, so a long fetch or long poll must still match). A match CONSUMES its
  // record, so a later request to the same URL is shown, and only fetch/XHR
  // timing entries can match, so an <img> or <script> for a URL a fetch is
  // loading is never swallowed.
  // A record holds ABSOLUTE URLs for BOTH the page URL and the rerouted /b/
  // URL: Resource Timing reports the URL actually fetched (the rerouted one),
  // while a bare-relative request is stored as typed, so a raw string
  // comparison never matches and every fetch would appear twice.
  var WRAP_GRACE_MS = 2000;
  var MAX_WRAPPED = 200;
  var wrapped = [];
  function absUrl(u) {
    try { return new URL(String(u), location.href).href; } catch (e) {
      // intentionally not logged: an unparseable URL makes fetch/XHR reject on
      // their own, and the raw string is still the best key for the match.
      return String(u);
    }
  }
  function beginWrapped(url, routed) {
    var urls = [absUrl(url)];
    var r = absUrl(routed);
    if (r !== urls[0]) urls.push(r);
    var rec = { urls: urls, doneAt: 0 };
    wrapped.push(rec);
    while (wrapped.length > MAX_WRAPPED) evictWrapped();
    return rec;
  }
  // Over the cap, the oldest COMPLETED record goes first. A record still in
  // flight belongs to a live request whose Resource Timing entry has not
  // arrived yet; a burst of completed re-fetches must not push it out.
  function evictWrapped() {
    for (var i = 0; i < wrapped.length; i++) {
      if (wrapped[i].doneAt !== 0) {
        wrapped.splice(i, 1);
        return;
      }
    }
    wrapped.shift();
  }
  function endWrapped(rec) {
    rec.doneAt = Date.now();
  }
  // Consumes the oldest record for this URL, if any. Records still in flight
  // (doneAt 0) never expire; a completed one expires after the grace period.
  function consumeWrapped(url) {
    var u = absUrl(url);
    var now = Date.now();
    wrapped = wrapped.filter(function (rec) {
      return rec.doneAt === 0 || now - rec.doneAt <= WRAP_GRACE_MS;
    });
    for (var i = 0; i < wrapped.length; i++) {
      if (wrapped[i].urls.indexOf(u) !== -1) {
        wrapped.splice(i, 1);
        return true;
      }
    }
    return false;
  }
  // Only entries the page's own fetch/XHR produced can match a wrapper record.
  // A sendBeacon is included: the beacon wrapper posts its own row, and its
  // Resource Timing entry would otherwise appear a second time as an anonymous
  // GET with no method or body.
  function isWrapperInitiated(entry) {
    return entry.initiatorType === "fetch" || entry.initiatorType === "xmlhttprequest" || entry.initiatorType === "beacon";
  }

  // Chromium delivers the one navigation entry to a buffered observer more than
  // once — first while the document is still loading (duration 0 even though the
  // response has already been received, so `responseEnd > 0` cannot tell them
  // apart) and again once the load event has fired. Posting every delivery
  // renders the page's own document as several rows, and posting the first one
  // shows a meaningless 0 ms, so the row is posted once, from the finished
  // entry. loadEventEnd is the discriminator.
  var navPosted = false;
  if (window.PerformanceObserver) {
    try {
      var po = new PerformanceObserver(function (list) {
        list.getEntries().forEach(function (e) {
          if (e.entryType !== "resource" && e.entryType !== "navigation") return;
          if (e.entryType === "navigation") {
            if (navPosted || !(e.loadEventEnd > 0)) return;
            navPosted = true;
          }
          var url = e.name || "";
          if (!url || url.indexOf("data:") === 0 || url.indexOf("blob:") === 0) return;
          if (isWrapperInitiated(e) && consumeWrapped(url)) return;
          // Resource Timing carries no method; "-" marks it unknown rather than
          // guessing from initiatorType (fetch/xhr/img/script are not methods).
          // responseStatus is 0 when the engine withholds it (cross-origin
          // without Timing-Allow-Origin); the SPA maps a non-number to 0 too.
          var ms = Math.round(e.duration);
          var id = localId();
          post({
            type: "ocode:browse:network",
            requestId: id,
            method: "-",
            url: url,
            status: e.responseStatus,
            duration: ms,
            durationMs: ms,
            ts: Math.round(performance.timeOrigin + e.startTime),
            size: e.transferSize,
          });
          // Native script/link loads bypass fetch/XHR, so their only signal is
          // this timing entry. Re-fetch same-origin, non-proxied resources once
          // to capture the body under this row's requestId. Only an explicit 0
          // skips: that is the engine withholding the status. WebKit and Safari
          // do not expose responseStatus at all (undefined), and the re-fetch
          // still runs there, and its response status fills the row's status.
          if (e.responseStatus !== 0) maybeRefetchBody(id, url, e.initiatorType, typeof e.responseStatus !== "number");
        });
      });
      po.observe({ type: "resource", buffered: true });
      po.observe({ type: "navigation", buffered: true });
    } catch (e) { /* intentionally not logged: PerformanceObserver is optional */ }
  }

  if (window.fetch) {
    var origFetch = window.fetch.bind(window);
    window.fetch = function (input, init) {
      var url = typeof input === "string" ? input : (input && input.url) || "";
      var method = (init && init.method) || (input && input.method) || "GET";
      var routed = reroute(url);
      var arg = routed === url ? input : routed;
      var start = Date.now();
      var id = localId();
      var what = method + " " + url;
      // Record both the page URL and the URL actually fetched (Resource Timing
      // reports the latter).
      var rec = beginWrapped(url, routed);
      // Rendered now, while the request is being made, not when the response
      // lands: a form that unmounts or clears its password meanwhile would leave
      // redaction nothing to match. Same timing as the XHR path.
      var postData = postDataOf(init, input, what);
      return origFetch(arg, init).then(
        function (res) {
          endWrapped(rec);
          var base = {
            type: "ocode:browse:network", requestId: id, method: method, url: url,
            status: res.status, duration: Date.now() - start, durationMs: Date.now() - start, ts: start,
            requestHeaders: reqHeadersOf(init, input),
            responseHeaders: headersToObj(res.headers),
            postData: postData,
            size: responseSize(res),
          };
          // A readable body exists for same-origin ("basic") and CORS-enabled
          // ("cors") responses only; an opaque response hides it. Clone so the
          // page still consumes the original stream. `contentType` always
          // travels, so the expanded row can name the type even when the body
          // is binary and not decoded.
          var ct = res.headers.get("content-type") || "";
          base.contentType = ct || undefined;
          // The row is posted now, before any body is read, so a response that
          // never settles (SSE, a long chunked stream) still shows up in the
          // panel. The body follows as its own message with the same requestId.
          post(base);
          if ((res.type === "basic" || res.type === "cors" || res.type === "default") && capturesBody(ct)) {
            captureBody(res, id, what);
          }
          return res;
        },
        function (err) {
          endWrapped(rec);
          post({ type: "ocode:browse:network", requestId: id, method: method, url: url, status: 0, duration: Date.now() - start, durationMs: Date.now() - start, ts: start, requestHeaders: reqHeadersOf(init, input), postData: postData });
          throw err;
        }
      );
    };
  }

  // --- XMLHttpRequest ---
  var XHR = window.XMLHttpRequest;
  if (XHR) {
    var open = XHR.prototype.open;
    var send = XHR.prototype.send;
    var setReqHeader = XHR.prototype.setRequestHeader;
    XHR.prototype.open = function (method, url) {
      var routed = reroute(url);
      this.__ocode = { method: method, url: url, routed: routed, start: 0, requestHeaders: {}, requestId: localId() };
      return open.apply(this, [method, routed].concat([].slice.call(arguments, 2)));
    };
    XHR.prototype.setRequestHeader = function (k, v) {
      if (this.__ocode) this.__ocode.requestHeaders[k] = v;
      return setReqHeader.apply(this, arguments);
    };
    XHR.prototype.send = function () {
      var self = this;
      if (self.__ocode) {
        self.__ocode.start = Date.now();
        var o0 = self.__ocode;
        var postData = requestBodyText(arguments[0], o0.method + " " + o0.url);
        // Recorded before send(): a synchronous XHR fires loadend inside send().
        var rec = beginWrapped(o0.url, o0.routed);
        self.addEventListener("loadend", function () {
          endWrapped(rec);
          var o = self.__ocode;
          var ct = self.getResponseHeader("content-type") || "";
          var msg = {
            type: "ocode:browse:network", requestId: o.requestId, method: o.method, url: o.url,
            status: self.status, duration: Date.now() - o.start, durationMs: Date.now() - o.start, ts: o.start,
            // Same redaction + bounds as the fetch path: the page's raw stored
            // copy is display data, never the wire value.
            requestHeaders: headersToObj(o.requestHeaders),
            responseHeaders: parseXHRHeaders(self.getAllResponseHeaders()),
            postData: postData,
            contentType: ct || undefined,
            size: headerSize(function (n) { return self.getResponseHeader(n); }),
          };
          // responseText is only readable for these responseTypes; any other
          // responseType leaves the row without a body, as the row shows.
          if ((self.responseType === "" || self.responseType === "text") && (!ct || isTextualType(ct))) {
            var c = capBody(self.responseText);
            msg.responseBody = c.body; msg.responseBodyTruncated = c.truncated;
          }
          post(msg);
        });
      }
      return send.apply(this, arguments);
    };
  }

  // --- navigator.sendBeacon ---
  // A beacon is fire-and-forget: the browser discards the response, so there is
  // no status, no response header and no response body to report. Wrapping it
  // still earns the row its real method and request body, which is the whole
  // reason analytics traffic used to appear as an unexpandable anonymous GET.
  // The beacon is NOT rerouted (it is not a fetch/XHR this script proxies), so
  // the record is matched against the URL as typed and freed immediately: the
  // call returns before any Resource Timing entry for it is queued.
  if (navigator.sendBeacon) {
    var origBeacon = navigator.sendBeacon.bind(navigator);
    navigator.sendBeacon = function (url, data) {
      var id = localId();
      var start = Date.now();
      var rec = beginWrapped(url, url);
      endWrapped(rec);
      post({
        type: "ocode:browse:network", requestId: id, method: "POST", url: String(url),
        status: 0, duration: 0, durationMs: 0, ts: start,
        postData: requestBodyText(data, "POST " + String(url)),
      });
      return origBeacon(url, data);
    };
  }

  // --- WebSocket (reroute ws/wss to the browse origin) ---
  // The route carries the upstream's HTTP-equivalent scheme (ws→http, wss→https)
  // because parseTarget only accepts http/https; the browser still dials the
  // browse origin over ws/wss per page protocol. handleLocal passes the 101
  // upgrade through untouched (HMR works). External wss endpoints route to
  // external mode, which streams HTTP — such sockets fail visibly in the
  // console (v1 limitation).
  var OrigWS = window.WebSocket;
  if (OrigWS) {
    var Wrapped = function (url, protocols) {
      var routed = url;
      if (/^wss?:\/\//i.test(url)) {
        try {
          var u = new URL(url);
          var scheme = u.protocol === "wss:" ? "https" : "http";
          var wsProto = location.protocol === "https:" ? "wss://" : "ws://";
          if (rootMode) {
            // Root mode: a same-upstream socket is on this origin's root; any
            // other upstream goes through the reserved route (rerouteRoot). A
            // socket already on this origin stays as typed.
            if (u.host !== location.host) {
              var routeRoot = sameUpstream(scheme, u.host) ? "" : "/__ocode/b/" + scheme + "/" + u.host;
              routed = wsProto + location.host + routeRoot + u.pathname + u.search;
            }
          } else {
            routed = wsProto + location.host + browseBase() + "/" + scheme + "/" + u.host + u.pathname + u.search;
          }
        } catch (e) { routed = url; }
      }
      return protocols === undefined ? new OrigWS(routed) : new OrigWS(routed, protocols);
    };
    Wrapped.prototype = OrigWS.prototype;
    Wrapped.CONNECTING = OrigWS.CONNECTING; Wrapped.OPEN = OrigWS.OPEN;
    Wrapped.CLOSING = OrigWS.CLOSING; Wrapped.CLOSED = OrigWS.CLOSED;
    window.WebSocket = Wrapped;
  }

  // --- runtime-injected <script>/<link> reroute (webpack/Next.js lazy chunks) ---
  // Lazy chunks never appear in the initial HTML, so the server-side rewrite
  // (Part 04) cannot see them: webpack assigns script.src / link.href at
  // runtime with root-relative or absolute URLs that would resolve against the
  // browse origin ROOT and 404 (ChunkLoadError, blank SPA). Hook the DOM
  // properties so every assignment flows through reroute(). Parsed markup does
  // not invoke the JS setters, so server-rewritten tags are untouched; native
  // dynamic import() remains uncatchable here (documented at the top).
  function hookURLProp(proto, prop) {
    var desc = Object.getOwnPropertyDescriptor(proto, prop);
    if (!desc || !desc.set) return;
    Object.defineProperty(proto, prop, {
      configurable: true,
      enumerable: desc.enumerable,
      get: desc.get,
      set: function (v) {
        return desc.set.call(this, reroute(v));
      }
    });
  }
  try {
    hookURLProp(HTMLScriptElement.prototype, "src");
    hookURLProp(HTMLLinkElement.prototype, "href");
  } catch (e) {
    // Old engine without element prototypes: chunks are best-effort anyway.
    // intentionally not logged: benign fallback
  }
  // setAttribute bypasses the property setters; cover the script/link exotic
  // path too so no injected chunk URL escapes the /b/ route.
  if (Element && Element.prototype && Element.prototype.setAttribute) {
    var origSetAttr = Element.prototype.setAttribute;
    Element.prototype.setAttribute = function (name, value) {
      var low = String(name).toLowerCase();
      if ((low === "src" || low === "href") && (this instanceof HTMLScriptElement || this instanceof HTMLLinkElement)) {
        value = reroute(value);
      }
      return origSetAttr.call(this, name, value);
    };
  }

  // --- navigation hint (DISPLAY-UNTRUSTED) ---
  // The authoritative address bar is driven by server nav events (Part 07).
  // This is only a low-latency hint the SPA MAY use; the SPA must not treat it
  // as authoritative because page JS controls it and could spoof the URL.
  // kind "push" = history.pushState (adds a Back entry); "traverse" = popstate
  // or hashchange (the page moved to an entry it already has); "replace" =
  // replaceState. A URL equal to the last one posted is not re-sent: routers
  // call pushState/replaceState for the same route again and again.
  var lastNavURL = "";
  function navHint(kind) {
    var u = originalURL();
    if (!u || u === lastNavURL) return;
    lastNavURL = u;
    post({ type: "ocode:browse:nav", url: u, kind: kind, ts: Date.now() });
  }
  var ps = history.pushState, rs = history.replaceState;
  history.pushState = function () { var r = ps.apply(this, arguments); navHint("push"); return r; };
  history.replaceState = function () { var r = rs.apply(this, arguments); navHint("replace"); return r; };
  window.addEventListener("popstate", function () { navHint("traverse"); });
  window.addEventListener("hashchange", function () { navHint("traverse"); });

  // --- page title (DISPLAY ONLY) ---
  // The tab strip shows the site's own <title>, including JS-driven changes.
  // Titles are display data only: the SPA never uses them for navigation or
  // the address bar. originalURL() reconstructs the site URL from the /b/
  // route so the SPA can drop titles that don't match the current surface.
  function originalURL() {
    // Root mode: the document path already is the upstream path.
    if (rootMode) return upScheme + "://" + upHost + location.pathname + location.search + location.hash;
    // location.pathname === {prefix}/b/{stateKey}/{scheme}/{host}/{path...}
    // The {prefix}/b/{stateKey} part is stripped so the scheme/host/path can
    // be read back out; under a prefixed mount the leading "/b/..." anchor
    // would not match and the title would be lost entirely.
    var rest = location.pathname.slice(mountBase().length);
    var m = rest.match(/^\/b\/[^/]+\/([^/]+)\/([^/]+)(\/.*)?$/);
    if (!m) return "";
    var scheme = m[1], host = m[2], path = m[3] || "/";
    if (scheme !== "http" && scheme !== "https") return "";
    return scheme + "://" + host + path + location.search + location.hash;
  }
  var lastTitle = null;
  function reportTitle() {
    var t = "";
    try { t = document.title || ""; } catch (e) { t = ""; }
    if (t === lastTitle) return;
    lastTitle = t;
    post({ type: "ocode:browse:title", title: t, url: originalURL(), ts: Date.now() });
  }
  function watchTitle() {
    reportTitle();
    try {
      // characterData on the <title> node covers text edits; childList +
      // subtree on <head> covers title-node replacement (SPA re-renders).
      // Setting document.title mutates the <title> node's text, so no
      // setter wrapping is needed.
      var root = document.head || document.documentElement;
      if (root && window.MutationObserver) {
        var obs = new MutationObserver(function () { reportTitle(); });
        obs.observe(root, { childList: true, characterData: true, subtree: true });
      }
    } catch (e) { /* old engine: the initial report stands */ }
  }
  if (document.readyState === "loading") {
    document.addEventListener("DOMContentLoaded", watchTitle);
  } else {
    watchTitle();
  }

  // --- find in page (local mode) ---
  // The SPA's find bar posts {type:"ocode:browse:find", action:"search"|"step"|"close",
  // query, caseSensitive, wholeWord} and reads back {type:"ocode:browse:find-result",
  // count, current}. Matching walks text nodes, so nothing is wrapped; highlights are
  // one absolutely positioned overlay of our own, pointer-events:none, repainted on
  // scroll/resize and removed on close. Results are display-only: a hostile page could
  // forge them, which buys it nothing beyond a wrong match counter.
  var findLayer = null;
  var findIndex = null;
  var findMatchesArr = [];
  var findCurrent = 0;
  var findCase = false;
  var findWhole = false;
  var findRaf = 0;
  // Set by any search, cleared on close: Esc must be able to close the bar even
  // when the query has no matches.
  var findOpen = false;
  var FIND_MAX_RECTS = 3000;
  var FIND_SKIP = { SCRIPT: 1, STYLE: 1, NOSCRIPT: 1, TEMPLATE: 1 };
  var FIND_BLOCK = {};
  "ADDRESS,ARTICLE,ASIDE,BLOCKQUOTE,BR,CAPTION,DD,DIV,DL,DT,FIGCAPTION,FIGURE,FOOTER,FORM,H1,H2,H3,H4,H5,H6,HEADER,HR,LI,MAIN,NAV,OL,P,PRE,SECTION,TABLE,TBODY,TD,TFOOT,TH,THEAD,TR,UL"
    .split(",").forEach(function (tag) { FIND_BLOCK[tag] = 1; });

  function findEscape(s) { return s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"); }

  function findBuildIndex(root) {
    var segs = [];
    var text = "";
    (function walk(node) {
      if (node.nodeType === 3) {
        var data = node.data;
        if (!data) return;
        segs.push({ node: node, start: text.length, len: data.length });
        text += data;
        return;
      }
      if (node.nodeType !== 1) return;
      var tag = String(node.tagName || "").toUpperCase();
      if (FIND_SKIP[tag]) return;
      if (node.id === "__ocode_find_layer") return;
      var block = FIND_BLOCK[tag] ? 1 : 0;
      if (block) text += "\n";
      for (var i = 0; i < node.childNodes.length; i++) walk(node.childNodes[i]);
      if (block) text += "\n";
    })(root);
    return { text: text, segs: segs };
  }

  function findMatches(index, query) {
    if (!query) return [];
    var re;
    try {
      re = new RegExp(findWhole ? "\\b(?:" + findEscape(query) + ")\\b" : findEscape(query), findCase ? "g" : "gi");
    } catch (e) { return []; }
    var out = [];
    var m;
    while ((m = re.exec(index.text)) !== null) {
      out.push({ start: m.index, end: m.index + m[0].length });
      if (m[0].length === 0) re.lastIndex++;
    }
    return out;
  }

  function findLocate(index, pos) {
    for (var i = 0; i < index.segs.length; i++) {
      var seg = index.segs[i];
      if (pos >= seg.start && pos <= seg.start + seg.len) return { node: seg.node, offset: pos - seg.start };
    }
    return null;
  }

  function findRange(index, m) {
    var start = findLocate(index, m.start);
    var end = findLocate(index, m.end);
    if (!start || !end) return null;
    var range = document.createRange();
    range.setStart(start.node, start.offset);
    range.setEnd(end.node, end.offset);
    return range;
  }

  function findRemoveLayer() {
    if (findLayer && findLayer.parentNode) findLayer.parentNode.removeChild(findLayer);
    findLayer = null;
  }

  function findPaint() {
    findRemoveLayer();
    if (!findMatchesArr.length || !findIndex) return;
    var doc = document.documentElement;
    if (!doc) return;
    var sx = window.scrollX || doc.scrollLeft || 0;
    var sy = window.scrollY || doc.scrollTop || 0;
    var layer = document.createElement("div");
    layer.id = "__ocode_find_layer";
    layer.style.cssText = "position:absolute;left:0;top:0;width:0;height:0;pointer-events:none;z-index:2147483647;";
    var painted = 0;
    for (var i = 0; i < findMatchesArr.length && painted < FIND_MAX_RECTS; i++) {
      var range = findRange(findIndex, findMatchesArr[i]);
      if (!range) continue;
      var rects = range.getClientRects();
      for (var j = 0; j < rects.length && painted < FIND_MAX_RECTS; j++) {
        var cr = rects[j];
        if (cr.width <= 0 || cr.height <= 0) continue;
        var box = document.createElement("div");
        box.style.cssText =
          "position:absolute;border-radius:2px;pointer-events:none;background:" +
          (i === findCurrent ? "rgba(249,115,22,0.60)" : "rgba(250,204,21,0.45)") +
          ";left:" + (cr.left + sx) + "px;top:" + (cr.top + sy) + "px;width:" + cr.width + "px;height:" + cr.height + "px;";
        layer.appendChild(box);
        painted++;
      }
    }
    doc.appendChild(layer);
    findLayer = layer;
  }

  function findReveal() {
    if (!findIndex || !findMatchesArr.length) return;
    var range = findRange(findIndex, findMatchesArr[findCurrent]);
    var node = range ? range.startContainer : null;
    var el = node ? (node.nodeType === 1 ? node : node.parentElement) : null;
    if (!el || typeof el.scrollIntoView !== "function") return;
    try { el.scrollIntoView({ block: "center", inline: "nearest" }); }
    catch (e) { el.scrollIntoView(); }
  }

  function findSchedule() {
    if (findRaf) return;
    findRaf = requestAnimationFrame(function () { findRaf = 0; findPaint(); });
  }

  var findListening = false;
  function findAttach() {
    if (findListening) return;
    findListening = true;
    window.addEventListener("scroll", findSchedule, true);
    window.addEventListener("resize", findSchedule);
  }
  function findDetach() {
    if (!findListening) return;
    findListening = false;
    window.removeEventListener("scroll", findSchedule, true);
    window.removeEventListener("resize", findSchedule);
  }

  function findReport() {
    post({ type: "ocode:browse:find-result", count: findMatchesArr.length, current: findCurrent, ts: Date.now() });
  }

  function findSearch(query, caseSensitive, wholeWord) {
    findCase = !!caseSensitive;
    findWhole = !!wholeWord;
    findIndex = findBuildIndex(document.body || document.documentElement);
    findMatchesArr = findMatches(findIndex, query);
    findOpen = true;
    findCurrent = 0;
    if (findMatchesArr.length) findAttach(); else findDetach();
    findPaint();
    if (findMatchesArr.length) findReveal();
    findReport();
  }

  function findStep(dir) {
    if (!findMatchesArr.length) return;
    findCurrent = ((findCurrent + dir) % findMatchesArr.length + findMatchesArr.length) % findMatchesArr.length;
    findPaint();
    findReveal();
    findReport();
  }

  function findClose() {
    findDetach();
    findRemoveLayer();
    findIndex = null;
    findMatchesArr = [];
    findOpen = false;
    findCurrent = 0;
  }

  window.addEventListener("message", function (e) {
    if (e.origin !== spaOrigin) return;
    var d = e.data;
    if (!d || typeof d !== "object" || d.stateKey !== stateKey || d.type !== "ocode:browse:find") return;
    if (d.action === "search") findSearch(String(d.query || ""), d.caseSensitive, d.wholeWord);
    else if (d.action === "step") findStep(Number(d.dir) < 0 ? -1 : 1);
    else if (d.action === "close") findClose();
  });

  // The find shortcuts are pressed while the PAGE has focus, and this frame is
  // cross-origin to the SPA, so the SPA's window listener never sees them. Catch
  // them here and forward them as a message; the SPA owns the bar.
  document.addEventListener("keydown", function (e) {
    var mod = e.ctrlKey || e.metaKey;
    var key = String(e.key || "").toLowerCase();
    var action = "";
    if (mod && !e.altKey && key === "f") action = "open";
    else if (e.key === "F3" || (mod && key === "g")) action = e.shiftKey ? "prev" : "next";
    else if (e.key === "Escape" && findOpen) action = "close";
    if (!action) return;
    e.preventDefault();
    post({ type: "ocode:browse:find-key", action: action, ts: Date.now() });
  }, true);

  // --- scroll position (reported only; the SPA owns persistence) ---
  // The page REPORTS scrollY; the SPA persists it. A proxied page must never
  // write application storage directly, so restore arrives via window message
  // from the SPA origin and is applied here.
  var lastScrollY = -1;
  var scrollTimer = null;
  function reportScroll() {
    var y = 0;
    try { y = window.scrollY || 0; } catch (e) { y = 0; }
    if (y === lastScrollY) return;
    lastScrollY = y;
    post({ type: "ocode:browse:scroll", y: y, url: originalURL(), ts: Date.now() });
  }
  window.addEventListener("scroll", function () {
    if (scrollTimer) return;
    scrollTimer = setTimeout(function () { scrollTimer = null; reportScroll(); }, 300);
  }, { passive: true });
  window.addEventListener("message", function (e) {
    if (e.origin !== spaOrigin) return;
    var d = e.data;
    if (!d || typeof d !== "object") return;
    if (d.stateKey !== stateKey || d.type !== "ocode:browse:restore-scroll") return;
    var y = Number(d.y);
    if (!(y > 0)) return;
    try {
      if ("scrollRestoration" in history) history.scrollRestoration = "manual";
      window.scrollTo(0, y);
      lastScrollY = y;
    } catch (err) { /* benign teardown/restriction noise */ }
  });
  // --- login autofill (LOCAL MODE, TOP FRAME ONLY) ---
  // A visible password field plus its username field is a login. The key icon
  // is a hint: its click asks the SPA to start a fill (request-fill carries no
  // values), and the fill itself is still the SPA's to start. Capture happens
  // on submit, or on a submit-like click, never on a bare input or change. Only
  // the top frame detects, shows the icon, fills or captures, so an embedded
  // frame cannot make a login of its own fill or report.
  var TEXT_LIKE = { text: true, email: true, tel: true };
  var CAPTURE_DEDUPE_MS = 5000;
  var lastCapture = { key: "", at: 0 };
  var autofillHost = null;
  var autofillTarget = null;
  var autofillHideTimer = null;
  var ICON_SIZE = 20;
  var ICON_INSET = 4;
  var ICON_STYLE = "button{position:absolute;left:0;top:0;width:20px;height:20px;margin:0;padding:0;border:0;border-radius:4px;background:#2563eb;color:#fff;cursor:pointer;display:flex;align-items:center;justify-content:center;}svg{pointer-events:none;}";
  var ICON_KEY_PATH = "M7 14a5 5 0 1 1 4.9-6H22v3h-2v2h-2v-2h-2.1A5 5 0 0 1 7 14zm0-3a2 2 0 1 0 0-4 2 2 0 0 0 0 4z";

  // The page document the SPA embeds directly: a direct child of the top-level
  // SPA window, not a sub-frame nested inside the page. Capture, the key icon
  // and the fill receiver run only there. A document with no parent at all
  // (window.parent === window) is not framed and is not a page frame.
  function isPageFrame() { return window.parent !== window && window.parent === window.top; }

  // Shown in the layout sense: no hidden attribute and no display:none or
  // visibility:hidden on the element or any ancestor.
  function isShown(el) {
    for (var n = el; n && n.nodeType === 1; n = n.parentElement) {
      if (n.hidden) return false;
      var cs = window.getComputedStyle(n);
      if (cs.display === "none" || cs.visibility === "hidden") return false;
    }
    return true;
  }

  function isTextLike(el) {
    return el.tagName === "INPUT" && TEXT_LIKE[el.type] === true;
  }

  // Visible password fields inside `scope` (a form, or document for all).
  function passwordFields(scope) {
    var out = [];
    var all = queryDeep('input[type="password"]');
    for (var i = 0; i < all.length; i++) {
      if (scope && scope !== document && !scope.contains(all[i])) continue;
      if (isShown(all[i])) out.push(all[i]);
    }
    return out;
  }

  // The username field of a password field: the first visible text-like input
  // in its form, else the nearest preceding visible text-like input in
  // document order.
  function usernameFor(pw) {
    if (pw.form) {
      var inForm = pw.form.querySelectorAll("input");
      for (var i = 0; i < inForm.length; i++) {
        if (inForm[i] !== pw && isTextLike(inForm[i]) && isShown(inForm[i])) return inForm[i];
      }
    }
    // The password's own tree (a shadow root, or the document).
    var root = pw.getRootNode ? pw.getRootNode() : document;
    var all = root.querySelectorAll("input");
    var idx = Array.prototype.indexOf.call(all, pw);
    for (var j = idx - 1; j >= 0; j--) {
      if (isTextLike(all[j]) && isShown(all[j])) return all[j];
    }
    return null;
  }

  // The login an element belongs to: a visible password field, or the username
  // field of one. Null for anything else.
  function loginFor(el) {
    if (!el || el.tagName !== "INPUT") return null;
    if (el.type === "password") return isShown(el) ? { password: el, username: usernameFor(el) } : null;
    if (!isTextLike(el)) return null;
    var pws = passwordFields(null);
    for (var i = 0; i < pws.length; i++) {
      if (usernameFor(pws[i]) === el) return { password: pws[i], username: el };
    }
    return null;
  }

  // The login a fill goes to: the one the user is focused in, else the first
  // visible login on the page.
  function activeLogin() {
    var fromFocus = loginFor(deepActiveElement());
    if (fromFocus) return fromFocus;
    var pws = passwordFields(null);
    return pws.length ? { password: pws[0], username: usernameFor(pws[0]) } : null;
  }

  // The native setter bypasses a framework's value tracker, so React or Vue
  // see the change when the bubbling input and change events fire.
  function setFieldValue(el, value) {
    var setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value").set;
    setter.call(el, value);
    el.dispatchEvent(new Event("input", { bubbles: true }));
    el.dispatchEvent(new Event("change", { bubbles: true }));
  }

  function fillLogin(username, password) {
    if (typeof password !== "string") return;
    var login = activeLogin();
    if (!login) return;
    if (login.username && typeof username === "string" && username !== "") setFieldValue(login.username, username);
    setFieldValue(login.password, password);
  }

  // Posts a submitted login. The same (username, password) pair is not posted
  // again within CAPTURE_DEDUPE_MS, so a form whose click and submit both fire
  // produces one save prompt.
  function captureLogin(scope) {
    if (!isPageFrame()) return;
    var pws = passwordFields(scope);
    var pw = null;
    for (var i = 0; i < pws.length; i++) {
      if (pws[i].value !== "") { pw = pws[i]; break; }
    }
    if (!pw) return;
    var user = usernameFor(pw);
    var username = user ? String(user.value || "") : "";
    var password = String(pw.value);
    var key = username + "\u0000" + password;
    var now = Date.now();
    if (key === lastCapture.key && now - lastCapture.at < CAPTURE_DEDUPE_MS) return;
    lastCapture = { key: key, at: now };
    sendCapture({ type: "ocode:browse:credentials-captured", stateKey: stateKey, site: bootSite, username: username, password: password });
  }

  // --- private login channel ---
  // The SPA hands each load of this frame one MessagePort (ocode:browse:vault-port,
  // posted to the page origin). A captured login goes over that port only: a
  // window postMessage would be forgeable by page script, which shares this
  // window. The port is accepted only from the SPA window, at the SPA origin, for
  // this stateKey, in a page frame, and exactly one port must arrive. The event is
  // stopped before page listeners run, so page script never sees the port.
  var vaultPort = null;
  var pendingCapture = null;
  window.addEventListener("message", function (e) {
    var d = reflectApply(getData, e, []);
    if (!d || typeof d !== "object" || d.type !== "ocode:browse:vault-port") return;
    if (reflectApply(getOrigin, e, []) !== spaOrigin || reflectApply(getSource, e, []) !== window.parent) return;
    if (d.stateKey !== stateKey || !isPageFrame()) return;
    var ports = reflectApply(getPorts, e, []);
    if (ports.length !== 1) return;
    reflectApply(eventStop, e, []);
    vaultPort = ports[0];
    if (pendingCapture) {
      reflectApply(portPost, vaultPort, [pendingCapture]);
      pendingCapture = null;
    }
  }, true);

  // Sends a captured login over the private port, or holds the latest one until
  // the port arrives (the SPA's load handler posts it after this document loads).
  function sendCapture(msg) {
    if (!vaultPort) {
      pendingCapture = msg;
      return;
    }
    reflectApply(portPost, vaultPort, [msg]);
  }

  // The icon lives in a closed shadow root on a host appended to body, so page
  // CSS cannot restyle it and page script cannot reach it. It is created once
  // and then only shown or hidden, so the body's child indexes stay stable.
  function ensureIcon() {
    if (!document.body) return null;
    if (autofillHost) {
      if (autofillHost.parentNode !== document.body) document.body.appendChild(autofillHost);
      return autofillHost;
    }
    var host = document.createElement("div");
    host.setAttribute("data-ocode-autofill", "");
    host.style.cssText = "position:fixed;left:0;top:0;width:0;height:0;margin:0;padding:0;border:0;overflow:visible;z-index:2147483647;display:none;";
    var root = host.attachShadow({ mode: "closed" });
    var style = document.createElement("style");
    style.textContent = ICON_STYLE;
    var btn = document.createElement("button");
    btn.type = "button";
    btn.title = "Fill from saved login";
    btn.setAttribute("aria-label", "Fill from saved login");
    var svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.setAttribute("viewBox", "0 0 24 24");
    svg.setAttribute("width", "14");
    svg.setAttribute("height", "14");
    svg.setAttribute("aria-hidden", "true");
    var path = document.createElementNS("http://www.w3.org/2000/svg", "path");
    path.setAttribute("fill", "currentColor");
    path.setAttribute("d", ICON_KEY_PATH);
    svg.appendChild(path);
    btn.appendChild(svg);
    // A press must not take focus from the field: the blur would hide the icon
    // before its click lands.
    btn.addEventListener("mousedown", function (e) { e.preventDefault(); });
    btn.addEventListener("click", function (e) {
      // Page script can dispatch a click; only the user's own click opens the picker.
      if (!e.isTrusted) return;
      e.preventDefault();
      post({ type: "ocode:browse:request-fill" });
    });
    root.appendChild(style);
    root.appendChild(btn);
    document.body.appendChild(host);
    autofillHost = host;
    return host;
  }

  function placeIcon() {
    if (!autofillHost || !autofillTarget) return;
    var r = autofillTarget.getBoundingClientRect();
    autofillHost.style.left = Math.round(r.right - ICON_SIZE - ICON_INSET) + "px";
    autofillHost.style.top = Math.round(r.top + (r.height - ICON_SIZE) / 2) + "px";
    autofillHost.style.display = "block";
  }

  function hideIcon() {
    clearTimeout(autofillHideTimer);
    autofillTarget = null;
    if (autofillHost) autofillHost.style.display = "none";
  }

  function showIconFor(el) {
    if (!isPageFrame() || !loginFor(el) || !ensureIcon()) return;
    clearTimeout(autofillHideTimer);
    autofillTarget = el;
    placeIcon();
  }

  document.addEventListener("focusin", function (e) { showIconFor(eventTarget(e)); }, true);
  document.addEventListener("focusout", function (e) {
    if (!autofillTarget || eventTarget(e) !== autofillTarget) return;
    // Short delay so a click on the icon lands before the icon goes away.
    clearTimeout(autofillHideTimer);
    autofillHideTimer = setTimeout(hideIcon, 150);
  }, true);
  window.addEventListener("scroll", placeIcon, true);
  window.addEventListener("resize", placeIcon);
  window.addEventListener("pagehide", hideIcon);

  // Only the user's own submit and click capture a login. A page script can
  // dispatch a synthetic event (isTrusted false), which must not post a login.
  document.addEventListener("submit", function (e) {
    if (!e.isTrusted) return;
    captureLogin(e.target);
  }, true);
  // A click on a button or submit input inside a login (or anywhere on a
  // formless page with a filled login) is the login being submitted, for SPA
  // logins that never fire a submit event. Picker mode owns clicks: a pick must
  // not post a login, and this listener runs before the picker's own.
  document.addEventListener("click", function (e) {
    if (pickOn) return;
    if (!e.isTrusted) return;
    var t = eventTarget(e);
    var btn = t && t.closest ? t.closest('button, input[type="submit"]') : null;
    if (!btn) return;
    captureLogin(btn.form || document);
  }, true);

  // URL().origin of a URL string, or "" when it does not parse.
  function originOf(raw) {
    try {
      return new URLCtor(raw).origin;
    } catch (err) {
      // intentionally not logged: an unparseable URL has no origin to match
      return "";
    }
  }
  // A fill is refused unless the SPA named this document's bootstrap site. In
  // prefix mode every site shares the browse origin, so only the served /b/ route
  // tells them apart. bootSite is "" when that route was unknown, which refuses too.
  // Never re-read the live location here: a page can pushState to another site's route.
  function fillSiteMatches(claimed) {
    if (typeof claimed !== "string" || bootSite === "") return false;
    return originOf(claimed) === bootSite;
  }
  window.addEventListener("message", function (e) {
    if (!isPageFrame()) return;
    if (e.origin !== spaOrigin || e.source !== window.parent) return;
    var d = e.data;
    if (!d || typeof d !== "object" || d.stateKey !== stateKey) return;
    if (d.type !== "ocode:browse:fill-credentials") return;
    if (!fillSiteMatches(d.origin)) return;
    fillLogin(d.username, d.password);
  });

  // --- DOM inspector + annotations (LOCAL MODE) ---
  // The SPA's DOM tab, element picker and annotation screenshot read the page
  // through these messages. Node paths ("0/3/1") are indices into childNodes
  // from documentElement, assigned here and resolved here, so the SPA never
  // needs a second traversal implementation. Every payload is display data:
  // the SPA renders node text as text, never as HTML.
  var INSPECT_MAX_NODES = 5000;
  var INSPECT_MAX_TEXT = 200;
  var pickOn = false;
  var hlEl = null;
  var libState = 0; // 0 = untouched, 1 = loading, 2 = ready, 3 = failed
  var libWaiters = [];
  var libURL = scriptSrc.replace(/\/__ocode_capture\.js(\?[^#]*)?$/, "/__ocode_capture_lib.js");
  // Cache-bust the lazy library by its own content hash (libV, injected with
  // the bootstrap). Only when the URL was actually rewritten: an empty
  // scriptSrc must stay "" so loadLib's "URL unresolved" guard still fires.
  if (libURL !== scriptSrc && cfg.libV) libURL += "?v=" + encodeURIComponent(cfg.libV);

  function elOf(node) {
    if (!node) return null;
    return node.nodeType === 1 ? node : node.parentElement || null;
  }

  // pathOf / nodeAtPath share one addressing scheme: the root documentElement
  // is "0", and each further segment is the index in parent.childNodes (text
  // and comment nodes included), so a path resolves to the SAME node later.
  function pathOf(node) {
    // The login key icon is ours, not the page's: it has no address, so the
    // picker and context menu can never target it.
    if (autofillHost && (node === autofillHost || autofillHost.contains(node))) return "";
    var segs = [];
    while (node && node !== document.documentElement) {
      var parent = node.parentNode;
      if (!parent) return "";
      var idx = 0;
      var sib = node;
      while ((sib = sib.previousSibling)) idx++;
      segs.unshift(String(idx));
      node = parent;
    }
    return node ? "0" + (segs.length ? "/" + segs.join("/") : "") : "";
  }

  function nodeAtPath(path) {
    if (typeof path !== "string" || path.indexOf("0") !== 0) return null;
    var segs = path.split("/").slice(1);
    var node = document.documentElement;
    for (var i = 0; i < segs.length; i++) {
      if (!node) return null;
      var idx = Number(segs[i]);
      if (!(idx >= 0) || !node.childNodes[idx]) return null;
      node = node.childNodes[idx];
    }
    return node || null;
  }

  function labelOf(el) {
    if (!el) return "";
    var out = String(el.tagName || "").toLowerCase();
    if (el.id) out += "#" + el.id;
    var cls = String(el.getAttribute("class") || "").trim().split(/\s+/).filter(Boolean).slice(0, 2);
    for (var i = 0; i < cls.length; i++) out += "." + cls[i];
    return out;
  }

  function isInjectedScript(node) {
    if (node.nodeType !== 1 || String(node.tagName || "").toLowerCase() !== "script") return false;
    var src = node.getAttribute("src") || "";
    if (src.indexOf("__ocode_capture") >= 0) return true;
    var text = node.textContent || "";
    return text.indexOf("__OCODE_BROWSE__") >= 0;
  }

  function sendTree(requestId) {
    var count = 0;
    var truncated = false;
    var root = document.documentElement;
    function walk(node, path) {
      var out = { id: path, tag: "node", attrs: {} };
      if (node.nodeType === 1) {
        out.tag = String(node.tagName || "").toLowerCase();
        for (var a = 0; a < node.attributes.length; a++) {
          out.attrs[node.attributes[a].name] = node.attributes[a].value;
        }
      } else if (node.nodeType === 3) {
        out.tag = "#text";
        out.text = String(node.nodeValue || "").trim().slice(0, INSPECT_MAX_TEXT);
        return out;
      } else {
        out.tag = "#" + String(node.nodeName || "").toLowerCase();
        return out;
      }
      if (count >= INSPECT_MAX_NODES) { truncated = true; return out; }
      var kids = [];
      for (var i = 0; i < node.childNodes.length; i++) {
        var kid = node.childNodes[i];
        if (kid.nodeType !== 1 && !(kid.nodeType === 3 && String(kid.nodeValue || "").trim() !== "")) continue;
        if (isInjectedScript(kid) || kid === autofillHost) continue;
        count++;
        kids.push(walk(kid, path + "/" + i));
        if (count >= INSPECT_MAX_NODES) { truncated = true; break; }
      }
      if (kids.length) out.children = kids;
      return out;
    }
    post({ type: "ocode:browse:inspector-tree", requestId: requestId, root: walk(root, "0"), truncated: truncated, ts: Date.now() });
  }

  function ensureHighlight() {
    if (hlEl && hlEl.parentNode) return hlEl;
    hlEl = document.createElement("div");
    hlEl.setAttribute("data-ocode-inspect", "");
    hlEl.style.cssText = "position:fixed;left:0;top:0;width:0;height:0;display:none;z-index:2147483647;pointer-events:none;box-sizing:border-box;border:2px solid #0ea5e9;background:rgba(14,165,233,0.12);border-radius:2px;";
    (document.body || document.documentElement).appendChild(hlEl);
    return hlEl;
  }

  function highlightEl(el) {
    if (!el) { hideHighlight(); return; }
    var r = el.getBoundingClientRect();
    var box = ensureHighlight();
    box.style.left = r.left + "px";
    box.style.top = r.top + "px";
    box.style.width = Math.max(1, r.width) + "px";
    box.style.height = Math.max(1, r.height) + "px";
    box.style.display = "block";
  }

  function hideHighlight() {
    if (hlEl) hlEl.style.display = "none";
  }

  function setPick(on) {
    pickOn = !!on;
    if (!pickOn) { hideHighlight(); try { document.documentElement.style.cursor = ""; } catch (e) { /* detached */ } return; }
    try { document.documentElement.style.cursor = "crosshair"; } catch (e) { /* detached */ }
  }

  function flushLib(err) {
    var waiters = libWaiters;
    libWaiters = [];
    for (var i = 0; i < waiters.length; i++) {
      try { waiters[i](err); } catch (e) { /* one waiter must not block the rest */ }
    }
  }

  function loadLib(cb) {
    if (window.htmlToImage) { cb(null); return; }
    if (libState === 3) { cb(new Error("capture library unavailable")); return; }
    libWaiters.push(cb);
    if (libState === 1) return;
    if (!libURL) { libState = 3; flushLib(new Error("capture library URL unresolved")); return; }
    libState = 1;
    var s = document.createElement("script");
    s.src = libURL;
    s.async = true;
    s.onload = function () {
      libState = window.htmlToImage ? 2 : 3;
      flushLib(libState === 2 ? null : new Error("capture library did not initialize"));
    };
    s.onerror = function () {
      libState = 3;
      flushLib(new Error("capture library failed to load"));
    };
    (document.head || document.documentElement).appendChild(s);
  }

  // clampRect fits a rect to an image of imgW x imgH px. Edges are rounded to
  // whole pixels and clipped to the image, so a rect hanging off any edge keeps
  // only the part that exists; nothing left gives a zero-size rect.
  function clampRect(r, imgW, imgH) {
    var x0 = Math.min(imgW, Math.max(0, Math.round(r.x)));
    var y0 = Math.min(imgH, Math.max(0, Math.round(r.y)));
    var x1 = Math.min(imgW, Math.max(x0, Math.round(r.x + r.w)));
    var y1 = Math.min(imgH, Math.max(y0, Math.round(r.y + r.h)));
    return { x: x0, y: y0, w: x1 - x0, h: y1 - y0 };
  }

  // cropToDataUrl copies `crop` (clamped to the image) onto a canvas with
  // `margin` px of white around it, then strokes `outline` at its place inside
  // the copy. Both rects are in image px, so the outline lands on the element
  // whether or not the crop was clamped at an edge.
  function cropToDataUrl(url, crop, outline, margin) {
    return new Promise(function (resolve, reject) {
      var img = new Image();
      img.onload = function () {
        try {
          var c = clampRect(crop, img.width, img.height);
          if (!(c.w > 0) || !(c.h > 0)) { reject(new Error("capture region is outside the page")); return; }
          var m = Math.round(margin);
          var ox = Math.round(outline.x) - c.x + m;
          var oy = Math.round(outline.y) - c.y + m;
          var out = document.createElement("canvas");
          out.width = c.w + m * 2;
          out.height = c.h + m * 2;
          var ctx = out.getContext("2d");
          ctx.fillStyle = "#ffffff";
          ctx.fillRect(0, 0, out.width, out.height);
          ctx.drawImage(img, c.x, c.y, c.w, c.h, m, m, c.w, c.h);
          ctx.strokeStyle = "#0ea5e9";
          ctx.lineWidth = 2;
          ctx.strokeRect(ox + 1, oy + 1, Math.round(outline.w) - 2, Math.round(outline.h) - 2);
          resolve(out.toDataURL("image/png"));
        } catch (e) {
          reject(e);
        }
      };
      img.onerror = function () { reject(new Error("captured image did not decode")); };
      img.src = url;
    });
  }

  function capturePath(requestId, path) {
    var el = elOf(nodeAtPath(path));
    if (!el) {
      post({ type: "ocode:browse:inspector-capture", requestId: requestId, error: "element not found", ts: Date.now() });
      return;
    }
    loadLib(function (err) {
      if (err) {
        post({ type: "ocode:browse:inspector-capture", requestId: requestId, error: String(err.message || err), ts: Date.now() });
        return;
      }
      var rect = el.getBoundingClientRect();
      var docEl = document.documentElement;
      var ratio = Math.min(2, window.devicePixelRatio || 1);
      var pad = 16 * ratio;
      var fullW = Math.max(docEl.scrollWidth, docEl.clientWidth);
      var fullH = Math.max(docEl.scrollHeight, docEl.clientHeight);
      // Above this size a whole-document render is not reliable (browser canvas
      // caps sit near 16M px), so the element alone is captured. Same outline,
      // less context.
      var full = fullW * ratio <= 12000 && fullH * ratio <= 12000 && fullW * fullH * ratio * ratio <= 16000000;
      var opts = {
        backgroundColor: "#ffffff",
        pixelRatio: ratio,
        cacheBust: true,
        // The inspector's own outline is chrome, not page content.
        filter: function (node) {
          return !(node && node.getAttribute && node.getAttribute("data-ocode-inspect") !== null);
        },
      };
      if (full) { opts.width = fullW; opts.height = fullH; }
      hideHighlight();
      window.htmlToImage.toPng(full ? docEl : el, opts).then(function (url) {
        var sw = Math.max(1, rect.width * ratio);
        var sh = Math.max(1, rect.height * ratio);
        if (full) {
          // Context is real page pixels: the crop is the element grown by pad,
          // clamped to the page image inside cropToDataUrl. The outline stays on
          // the element itself.
          var ex = (rect.left + (window.scrollX || 0)) * ratio;
          var ey = (rect.top + (window.scrollY || 0)) * ratio;
          return cropToDataUrl(url,
            { x: ex - pad, y: ey - pad, w: sw + pad * 2, h: sh + pad * 2 },
            { x: ex, y: ey, w: sw, h: sh }, 0);
        }
        // The element-only render is the element alone, so there are no
        // surrounding pixels to keep: white margin around the element.
        var own = { x: 0, y: 0, w: sw, h: sh };
        return cropToDataUrl(url, own, own, pad);
      }).then(function (dataUrl) {
        post({ type: "ocode:browse:inspector-capture", requestId: requestId, dataUrl: dataUrl, ts: Date.now() });
      }).catch(function (captureErr) {
        post({ type: "ocode:browse:inspector-capture", requestId: requestId, error: String((captureErr && captureErr.message) || captureErr), ts: Date.now() });
      });
    });
  }

  // Right-click is handled in the BUBBLE phase on purpose: a page that builds
  // its own context menu sets defaultPrevented, and then it keeps its menu.
  // Only a page that left the native menu alone gets the ocode menu.
  // Native menu wins outside a panel, on Shift, on text fields and selections:
  // the replacement menu has no Copy, Paste or spellcheck.
  function wantsNativeMenu(embedded, shiftKey, editable, selectedText) {
    return !embedded || !!shiftKey || !!editable || selectedText !== "";
  }

  function isEditableTarget(node) {
    var el = elOf(node);
    if (!el) return false;
    var tag = String(el.tagName || "").toLowerCase();
    return tag === "input" || tag === "textarea" || tag === "select" || !!el.isContentEditable;
  }

  // Middle-click on a link opens a background browser tab in the SPA (the
  // parent owns the tab strip; this script only reports the URL). Only
  // http(s) anchors, button 1 only. The parent re-validates and
  // rate-limits: a page can forge these messages.
  document.addEventListener("auxclick", function (e) {
    if (e.button !== 1 || e.defaultPrevented || window.parent === window) return;
    var el = elOf(e.target);
    var a = el && el.closest ? el.closest("a[href]") : null;
    if (!a) return;
    var href = a.href || "";
    if (!/^https?:\/\//i.test(href)) return;
    e.preventDefault();
    post({ type: "ocode:browse:newtab", url: href, ts: Date.now() });
  }, true);

  window.addEventListener("contextmenu", function (e) {
    if (pickOn || e.defaultPrevented) return;
    var selected = window.getSelection ? String(window.getSelection() || "") : "";
    if (wantsNativeMenu(window.parent !== window, e.shiftKey, isEditableTarget(e.target), selected)) return;
    var el = elOf(e.target);
    if (!el) return;
    e.preventDefault();
    post({ type: "ocode:browse:contextmenu", x: e.clientX, y: e.clientY, path: pathOf(el), label: labelOf(el), ts: Date.now() });
  });

  // Element picker: permanent capture listeners that early-return unless a
  // pick is in flight, so turning picking on never re-registers handlers.
  document.addEventListener("mousemove", function (e) {
    if (!pickOn) return;
    highlightEl(elOf(document.elementFromPoint(e.clientX, e.clientY)));
  }, true);
  document.addEventListener("mousedown", function (e) {
    if (!pickOn) return;
    e.preventDefault();
    e.stopPropagation();
  }, true);
  document.addEventListener("click", function (e) {
    if (!pickOn) return;
    e.preventDefault();
    e.stopPropagation();
    var el = elOf(document.elementFromPoint(e.clientX, e.clientY));
    setPick(false);
    post({ type: "ocode:browse:inspector-picked", path: el ? pathOf(el) : "", label: el ? labelOf(el) : "", ts: Date.now() });
  }, true);
  document.addEventListener("keydown", function (e) {
    if (!pickOn || e.key !== "Escape") return;
    e.preventDefault();
    e.stopPropagation();
    setPick(false);
    post({ type: "ocode:browse:inspector-picked", path: "", cancelled: true, ts: Date.now() });
  }, true);

  window.addEventListener("message", function (e) {
    if (e.origin !== spaOrigin) return;
    var d = e.data;
    if (!d || typeof d !== "object" || d.stateKey !== stateKey) return;
    // Replies reuse their request's type and carry the payload. Treating one as
    // a new request would loop forever whenever parent === window (a page
    // opened directly rather than embedded) and redo work already done.
    if (d.root || "dataUrl" in d || "error" in d) return;
    if (d.type === "ocode:browse:inspector-tree") { sendTree(d.requestId); return; }
    if (d.type === "ocode:browse:inspector-highlight") { highlightEl(d.path ? elOf(nodeAtPath(d.path)) : null); return; }
    if (d.type === "ocode:browse:inspector-pick-set") { setPick(d.on); return; }
    if (d.type === "ocode:browse:inspector-capture") { capturePath(d.requestId, d.path); return; }
  });

  // First report after load settles (images/fonts shift layout). A load also
  // means a NEW document: the SPA's local DOM tree and any armed picker point
  // at the old one, so it is told to drop them.
  window.addEventListener("load", function () {
    setTimeout(reportScroll, 500);
    post({ type: "ocode:browse:inspector-reset", ts: Date.now() });
  });
})();
