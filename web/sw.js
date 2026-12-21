// Storedit's service worker, written into the build by vite.config.ts.
//
// It keeps the app's own files, so it opens quickly and opens at all when the
// server cannot be reached, and it takes photos shared from a phone's gallery.
// It never keeps anything from /api: pictures and the library stay the server's.

const VERSION = "__VERSION__";
const SHELL = __SHELL__; // the page, its first script and styles, and the font
const CACHE = "storedit-" + VERSION;

self.addEventListener("install", (e) => {
  e.waitUntil(caches.open(CACHE).then((c) => c.addAll(SHELL)).then(() => self.skipWaiting()));
});

self.addEventListener("activate", (e) => {
  e.waitUntil(caches.keys()
    .then((keys) => Promise.all(keys.filter((k) => k.startsWith("storedit-") && k !== CACHE).map((k) => caches.delete(k))))
    .then(() => self.clients.claim()));
});

self.addEventListener("fetch", (e) => {
  const r = e.request, url = new URL(r.url);
  if (url.origin !== location.origin) return;
  if (r.method === "POST" && url.pathname === "/share") { e.respondWith(shared(r)); return; }
  if (r.method !== "GET" || url.pathname.startsWith("/api/") || url.pathname.startsWith("/s/")) return;
  if (r.mode === "navigate") {
    // The server first, so a new version shows at once; the kept page when it cannot be reached.
    e.respondWith(fetch(r).catch(() => caches.match("/").then((hit) => hit || Response.error())));
    return;
  }
  if (url.pathname.startsWith("/assets/")) { // names there carry a hash, so they never change
    e.respondWith(caches.match(r).then((hit) => hit || fetch(r).then((res) => {
      if (res.ok) { const copy = res.clone(); e.waitUntil(caches.open(CACHE).then((c) => c.put(r, copy))); }
      return res;
    })));
  }
});

// Sharing to Storedit: the files wait in IndexedDB until the page takes them. See src/saved.ts.
async function shared(r) {
  try {
    const files = (await r.formData()).getAll("media").filter((f) => typeof f !== "string");
    if (files.length) await keep(files);
  } catch { /* the page opens anyway, and says nothing arrived */ }
  return Response.redirect("/?shared", 303);
}

function keep(files) {
  return new Promise((ok, no) => {
    const o = indexedDB.open("storedit", 1);
    o.onupgradeneeded = () => { for (const s of ["shared", "backup"]) if (!o.result.objectStoreNames.contains(s)) o.result.createObjectStore(s, s === "shared" ? { autoIncrement: true } : undefined); };
    o.onerror = () => no(o.error);
    o.onsuccess = () => {
      const t = o.result.transaction("shared", "readwrite");
      t.objectStore("shared").add({ at: Date.now(), files });
      t.oncomplete = () => { o.result.close(); ok(); };
      t.onerror = () => { o.result.close(); no(t.error); };
    };
  });
}
