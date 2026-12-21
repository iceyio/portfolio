const CACHE = "portfolio-__BUILD_HASH__";
const OFFLINE_HTML = `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Offline</title><style>body{margin:0;min-height:100vh;display:grid;place-items:center;background:#0a0a0a;color:#f5f5f5;font:15px/1.6 system-ui,sans-serif;text-align:center;padding:24px}button{margin-top:14px;padding:9px 20px;border-radius:999px;border:1px solid rgba(255,255,255,.25);background:transparent;color:#fff;font:600 13px/1 system-ui,sans-serif;cursor:pointer}</style></head><body><main><h1>You're offline</h1><p>This page hasn't been cached yet. Reconnect and try again.</p><button onclick="location.reload()">Retry</button></main></body></html>`;

self.addEventListener("install", (e) => {
  e.waitUntil(self.skipWaiting());
});

self.addEventListener("activate", (e) => {
  e.waitUntil(
    caches.keys().then((keys) =>
      Promise.all(keys.filter((k) => k !== CACHE).map((k) => caches.delete(k)))
    ).then(() => self.clients.claim())
  );
});

self.addEventListener("fetch", (e) => {
  const req = e.request;
  if (req.method !== "GET") return;
  const url = new URL(req.url);
  if (url.origin !== self.location.origin || url.pathname === "/contact" || url.pathname === "/sw.js") return;

  // Immutable fingerprinted static assets: Cache-First.
  if (url.pathname.startsWith("/static/") && url.searchParams.has("v")) {
    e.respondWith(
      caches.open(CACHE).then(async (cache) => {
        const hit = await cache.match(req);
        if (hit) return hit;
        const res = await fetch(req);
        if (res.ok) cache.put(req, res.clone());
        return res;
      })
    );
    return;
  }

  // HTML document navigations: Network-First so templates & fingerprinted asset URLs never skew.
  const isNav = req.mode === "navigate" || (req.headers.get("accept") || "").includes("text/html");
  if (isNav) {
    e.respondWith(
      caches.open(CACHE).then(async (cache) => {
        try {
          const res = await fetch(req, { cache: "no-cache" });
          if (res && res.ok && !/no-store/.test(res.headers.get("cache-control") || "")) {
            cache.put(req, res.clone());
          }
          if (res) return res;
        } catch {}
        const cached = await cache.match(req);
        if (cached) return cached;
        return new Response(OFFLINE_HTML, {
          status: 503,
          headers: { "Content-Type": "text/html; charset=utf-8" },
        });
      })
    );
    return;
  }

  // HTMX read fragments: Stale-While-Revalidate.
  const isFrag = url.pathname === "/commits" || url.pathname === "/contributions";
  if (isFrag) {
    e.respondWith(
      caches.open(CACHE).then(async (cache) => {
        const cached = await cache.match(req);
        const update = fetch(req).then((res) => {
          // no-store marks an empty GitHub fragment from a failed fetch: don't keep it.
          if (res && res.ok && !/no-store/.test(res.headers.get("cache-control") || "")) cache.put(req, res.clone());
          return res;
        }).catch(() => null);

        if (cached) {
          e.waitUntil(update);
          return cached;
        }
        const net = await update;
        if (net) return net;
        return new Response("", { status: 503 });
      })
    );
  }
});
