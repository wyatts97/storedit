// What the phone keeps between visits, in IndexedDB: files shared from the
// gallery, waiting for the page (sw.js puts them there), and how far the last
// backup got. sw.js opens the same database, so both make the same stores.

const open = () => new Promise<IDBDatabase>((ok, no) => {
  const o = indexedDB.open("storedit", 1);
  o.onupgradeneeded = () => { for (const s of ["shared", "backup"]) if (!o.result.objectStoreNames.contains(s)) o.result.createObjectStore(s, s === "shared" ? { autoIncrement: true } : undefined); };
  o.onerror = () => no(o.error);
  o.onsuccess = () => ok(o.result);
});

async function run<T>(store: "shared" | "backup", mode: IDBTransactionMode, f: (s: IDBObjectStore) => IDBRequest<T>): Promise<T> {
  const db = await open();
  try {
    return await new Promise<T>((ok, no) => {
      const t = db.transaction(store, mode), q = f(t.objectStore(store));
      t.oncomplete = () => ok(q.result);
      t.onerror = t.onabort = () => no(t.error);
    });
  } finally { db.close(); }
}

/** Files shared from another app, oldest first. */
export async function sharedFiles(): Promise<{ key: IDBValidKey; files: File[] }[]> {
  const db = await open();
  try {
    return await new Promise((ok, no) => {
      const out: { key: IDBValidKey; files: File[] }[] = [];
      const t = db.transaction("shared"), c = t.objectStore("shared").openCursor();
      c.onsuccess = () => { if (c.result) { out.push({ key: c.result.key, files: (c.result.value as { files: File[] }).files }); c.result.continue(); } };
      t.oncomplete = () => ok(out);
      t.onerror = () => no(t.error);
    });
  } finally { db.close(); }
}
export const forgetShared = (key: IDBValidKey) => run("shared", "readwrite", (s) => s.delete(key));

/** A backup, as it stood when last written. Keys are size and sample. Done counts those that arrived or were already there. */
export interface Run { started: number; total: number; bytes: number; left: { key: string; name: string; size: number }[]; already: number; sent: number; failed: number }
export const lastRun = () => run<Run | undefined>("backup", "readonly", (s) => s.get("last"));
export const keepRun = (r: Run) => run("backup", "readwrite", (s) => s.put(r, "last"));
export const forgetRun = () => run("backup", "readwrite", (s) => s.delete("last"));
