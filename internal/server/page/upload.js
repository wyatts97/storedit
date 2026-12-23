// Sends files with an upload link, in pieces. What has arrived is kept, so a connection
// that breaks costs little. See inlet.go.
const PIECE = 16 * 1024 * 1024, AT_ONCE = 3, TRIES = 8; // pieces fit through a Cloudflare tunnel
const known = /\.(jpe?g|png|gif|webp|heic|heif|hif|dng|cr2|cr3|nef|nrw|arw|raf|orf|rw2|pef|srw|mp4|mov|m4v|mkv|webm)$/i;
const at = location.pathname.replace(/\/$/, "") + "/files";
const box = document.querySelector(".pick"), input = box.querySelector("input"), list = document.querySelector("ul");
const sum = document.querySelector(".sum"), [said, bar, again] = sum.children;
const jobs = [];
let ended = "";

const size = (n) => { let u = 0; while (n >= 1000 && u < 4) { n /= 1000; u++; } return `${n < 10 && u ? n.toFixed(1) : Math.round(n)} ${["B", "KB", "MB", "GB", "TB"][u]}`; };
const files = (n) => (n === 1 ? "1 file" : `${n.toLocaleString("en")} files`);
const sleep = (ms) => new Promise((ok) => setTimeout(ok, ms));
class Refused extends Error {}

function draw(j) {
  j.line.dataset.state = j.state;
  j.small.textContent = j.state === "failed" ? j.why : j.state === "done" ? "Sent" : j.state === "sending" ? `${Math.floor((100 * j.sent) / j.file.size)}% of ${size(j.file.size)}` : size(j.file.size);
  j.off.hidden = j.state === "done";
}
let frame = 0;
function total() {
  cancelAnimationFrame(frame);
  frame = requestAnimationFrame(() => {
    let all = 0, sent = 0, done = 0, failed = 0, left = 0, retry = false;
    for (const j of jobs) {
      if (j.state === "failed") { failed++; retry ||= j.again; continue; }
      all += j.file.size;
      sent += j.sent;
      if (j.state === "done") done++; else left++;
    }
    sum.hidden = !jobs.length;
    bar.hidden = !left;
    bar.value = all ? sent / all : 0;
    again.hidden = left > 0 || !retry || !!ended;
    said.textContent = left ? `Sending ${files(left)}, ${Math.floor((100 * sent) / all)}%. Keep this page open.` : [done && `${files(done)} sent.`, failed ? `${files(failed)} could not be sent.` : "You can close this page."].filter(Boolean).join(" ");
  });
}

function add(l) {
  for (const file of l) {
    const ok = known.test(file.name) && file.size > 0;
    const j = { file, sent: 0, state: ok ? "waiting" : "failed", why: ok ? "" : file.size ? "Only photos and videos can be sent." : "This file is empty.", again: ok, id: "", stop: new AbortController() };
    j.line = document.createElement("li");
    const name = document.createElement("span");
    name.textContent = file.name;
    j.small = document.createElement("small");
    j.off = document.createElement("button");
    j.off.type = "button";
    j.off.setAttribute("aria-label", `Remove ${file.name}`);
    j.off.innerHTML = '<svg viewBox="0 0 24 24" class="line" aria-hidden="true"><path d="M18 6 6 18M6 6l12 12"/></svg>';
    j.off.onclick = () => { j.stop.abort(); if (j.id) void fetch(`${at}/${j.id}`, { method: "DELETE" }).catch(() => {}); jobs.splice(jobs.indexOf(j), 1); j.line.remove(); total(); next(); };
    j.line.append(name, j.small, j.off);
    list.append(j.line);
    jobs.push(j);
    draw(j);
  }
  total();
  next();
}

function next() {
  let n = jobs.filter((j) => j.state === "sending").length;
  for (const j of jobs) {
    if (n >= AT_ONCE) break;
    if (j.state !== "waiting") continue;
    n++;
    j.state = "sending";
    draw(j);
    void work(j);
  }
  void awake(n > 0);
}

async function work(j) {
  try {
    if (ended) throw new Refused(ended);
    await send(j);
    j.state = "done";
    j.sent = j.file.size;
  } catch (e) {
    if (j.stop.signal.aborted) return;
    j.state = "failed";
    j.why = e.message;
    j.again = !(e instanceof Refused);
  }
  draw(j);
  total();
  next();
}

const says = async (status, text) => {
  text = text.trim();
  if (status === 410 || status === 403) ended = text; // for every file
  return status >= 500 && status !== 507 || [400, 404, 412, 423].includes(status) ? new Error(text) : new Refused(status === 413 && text.startsWith("<") ? "This file is too large for the server." : text || `The server answered ${status}.`);
};

async function send(j) {
  for (let failures = 0; ;) {
    try {
      if (!j.id) {
        const r = await fetch(at, { method: "POST", signal: j.stop.signal, headers: { "Content-Type": "application/json" }, body: JSON.stringify({ name: j.file.name, size: j.file.size, modified: j.file.lastModified }) });
        if (!r.ok) throw await says(r.status, await r.text());
        j.id = (await r.json()).id;
        j.at = 0;
      }
      for (;;) {
        const a = await piece(j);
        if (a.done) return;
        if (a.offset > j.at) failures = 0;
        j.at = a.offset;
      }
    } catch (e) {
      if (j.stop.signal.aborted || e instanceof Refused) throw e;
      if (++failures > TRIES) throw new Error("The connection kept breaking. Try again when it is steadier.");
      await sleep(Math.min(30_000, 500 * 2 ** failures));
      if (j.stop.signal.aborted) throw e;
    }
  }
}

/** fetch cannot say how much has been sent, so this is an XMLHttpRequest. */
function piece(j) {
  return new Promise((ok, no) => {
    const x = new XMLHttpRequest();
    const show = (n) => { j.sent = Math.min(j.file.size, n); draw(j); total(); };
    x.open("PATCH", `${at}/${j.id}?at=${j.at}`);
    show(j.at);
    x.upload.onprogress = (e) => show(j.at + e.loaded);
    x.onload = async () => {
      if (x.status === 200 || x.status === 409) { ok(JSON.parse(x.responseText)); return; } // 409 says how far it got
      if ([400, 404, 412].includes(x.status)) j.id = ""; // the server dropped it: start over
      no(await says(x.status, x.responseText));
    };
    x.onerror = x.onabort = () => no(new Error("The connection broke."));
    j.stop.signal.addEventListener("abort", () => x.abort(), { once: true });
    x.send(j.file.slice(j.at, j.at + PIECE));
  });
}

again.onclick = () => {
  for (const j of jobs) if (j.state === "failed" && j.again) { j.state = "waiting"; draw(j); }
  total();
  next();
};
input.onchange = () => { add([...input.files]); input.value = ""; };
for (const e of ["dragover", "drop"]) addEventListener(e, (x) => x.preventDefault()); // or the browser opens the file
let deep = 0;
addEventListener("dragenter", () => { deep++; box.dataset.over = ""; });
addEventListener("dragleave", () => { if (--deep <= 0) { deep = 0; delete box.dataset.over; } });
addEventListener("drop", (e) => { deep = 0; delete box.dataset.over; add([...e.dataTransfer.files].filter((f) => f.size || f.type)); });
addEventListener("beforeunload", (e) => { if (jobs.some((j) => j.state === "sending" || j.state === "waiting")) e.preventDefault(); });

// A phone that goes to sleep stops sending.
let lock = null;
async function awake(on) {
  if (on && !lock) lock = (await navigator.wakeLock?.request("screen").catch(() => null)) ?? null;
  else if (!on && lock) { const l = lock; lock = null; await l.release().catch(() => {}); }
}
document.addEventListener("visibilitychange", () => { if (!document.hidden && jobs.some((j) => j.state === "sending")) { lock = null; void awake(true); } });
