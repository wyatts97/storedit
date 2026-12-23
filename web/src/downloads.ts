// On an iPhone or iPad, a download in an app on the home screen fills the app with a page about the
// file that has no way back: only closing the app helps (https://bugs.webkit.org/show_bug.cgi?id=290847).
// So there the app gets the file itself and gives it to the phone's share sheet, which can save it to
// Photos or Files. Everywhere else, also in Safari on the same phone, the browser downloads as always.

export const trapped = "standalone" in navigator && navigator.standalone === true && CSS.supports("-webkit-touch-callout", "none"); // the last is not so on a Mac, which does it well

/** A file to hand over: from an address of the server, which names it, or one that was made here. */
export type Wanted = { url: string } | { file: File };

export const handOver = (w: Wanted) => void import("./HandOver.tsx").then((h) => h.show(w), () => {}); // parts.tsx tells when it is missing

/** Takes over all links that download. */
export function catchDownloads() {
  if (!trapped) return;
  document.addEventListener("click", (e) => {
    const a = (e.target as Element).closest?.<HTMLAnchorElement>("a[download]");
    if (!a) return;
    e.preventDefault();
    handOver({ url: a.href });
  });
}

/** The name in a Content-Disposition header, as the server writes it. */
export function nameIn(header: string | null): string {
  const coded = /filename\*=utf-8''([^;]+)/i.exec(header ?? "")?.[1];
  if (coded) try { return decodeURIComponent(coded); } catch { /* the plain one, then */ }
  const m = /filename=(?:"((?:\\.|[^"\\])*)"|([^;]+))/i.exec(header ?? "");
  return m?.[1]?.replace(/\\(.)/g, "$1") || m?.[2]?.trim() || "file";
}
