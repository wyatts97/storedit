// Hears from the server when the library changes, also when someone else or another device
// changed it. Only while the page is on the screen. See internal/server/live.go.

/** Calls heard after each change, until the answer is called. */
export function live(heard: () => void): () => void {
  let line: EventSource | null = null, last = "", timer = 0;
  const close = () => { clearTimeout(timer); line?.close(); line = null; };
  const open = () => {
    clearTimeout(timer);
    if (line || document.hidden) return;
    line = new EventSource("/api/live");
    line.onmessage = (e) => { // the first one after coming back says whether something was missed
      if (last && e.data !== last) heard();
      last = e.data;
    };
    line.onerror = () => { // it opens again by itself, unless the server refused it
      if (line?.readyState !== EventSource.CLOSED) return;
      close();
      timer = window.setTimeout(open, 30_000);
    };
  };
  const seen = () => { if (document.hidden) close(); else open(); };
  document.addEventListener("visibilitychange", seen);
  open();
  return () => { document.removeEventListener("visibilitychange", seen); close(); };
}
