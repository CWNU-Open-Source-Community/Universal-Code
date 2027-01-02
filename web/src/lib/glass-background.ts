import { useSyncExternalStore } from "react";
import { maximumImageBytes } from "../api/image-attachments";

interface GlassBackground {
  name?: string;
  damaged?: boolean;
  busy: boolean;
  error?: "invalid" | "storage" | "read" | "restore" | "changed";
}

const database = "universal-code.glass-background";
const subscribers = new Set<() => void>();
let state: GlassBackground = { busy: false };
let active = false;
let imageURL: string | undefined;
let imageVersion: string | undefined;
// null means no completed preview. undefined is an empty store with no version.
let previewVersion: string | null | undefined = null;
let channel: BroadcastChannel | undefined;
let revision = 0;
let pending = Promise.resolve();

function publish(next: GlassBackground) {
  state = next;
  subscribers.forEach((notify) => notify());
}

function subscribe(notify: () => void) {
  subscribers.add(notify);
  return () => subscribers.delete(notify);
}

export function useGlassBackground(): GlassBackground {
  return useSyncExternalStore(subscribe, () => state);
}

interface BackgroundRecord {
  file?: File;
  version?: string;
  conflict?: boolean;
}

// Older builds add or remove the file without changing the version key.
function backgroundVersion(id: unknown, hasFile: boolean): string | undefined {
  if (typeof id === "string") return hasFile ? id : "empty:" + id;
  return hasFile ? "" : undefined;
}

// Keep the original File key readable by older builds. Check the separate
// version and write both keys in one transaction, even for identical filenames.
function backgroundRecord(next?: File | null, expected?: string): Promise<BackgroundRecord> {
  return new Promise((resolve, reject) => {
    const open = indexedDB.open(database, 1);
    let blocked = false;
    open.onupgradeneeded = () => open.result.createObjectStore("images");
    open.onerror = () => reject(open.error);
    open.onblocked = () => {
      blocked = true;
      reject(new Error("Background storage blocked"));
    };
    open.onsuccess = () => {
      const db = open.result;
      try {
        if (blocked) return;
        const transaction = db.transaction("images", next === undefined ? "readonly" : "readwrite");
        const store = transaction.objectStore("images");
        const file = store.get("background");
        const version = store.get("version");
        let result: BackgroundRecord;
        version.onsuccess = () => {
          const current = backgroundVersion(version.result, file.result !== undefined);
          if (next === undefined || expected !== current) {
            result = { file: file.result, version: current, conflict: next !== undefined };
            return;
          }
          try {
            // A selection started before another window added and removed a
            // file must distinguish that removal from the original empty store.
            const id = crypto.randomUUID();
            if (next === null) store.delete("background");
            else store.put(next, "background");
            store.put(id, "version");
            result = { file: next ?? undefined, version: backgroundVersion(id, next !== null) };
          } catch { transaction.abort(); }
        };
        transaction.onabort = () => reject(transaction.error);
        transaction.oncomplete = () => resolve(result);
      } catch (error) {
        reject(error);
      } finally {
        db.close();
      }
    };
  });
}

function backgroundChannel() {
  try { return new window.BroadcastChannel(database); }
  catch { return undefined; }
}

function announceBackground() {
  // A local write may finish after the user leaves Mist.
  const sender = channel ?? backgroundChannel();
  try { sender?.postMessage(null); }
  catch { /* Other views can reload on focus. */ }
  finally { if (sender !== channel) sender?.close(); }
}

function refreshBackground() {
  if (active) void updateBackground(undefined, true);
}

async function validBackground(file: File): Promise<boolean> {
  if (!(file instanceof File) || !file.size || file.size > maximumImageBytes) return false;
  try {
    // The browser decoder accepts other formats even when a file is named .png.
    const header = String.fromCharCode(...new Uint8Array(await file.slice(0, 12).arrayBuffer()));
    const matches = file.type === "image/png" && header.startsWith("\x89PNG\r\n\x1a\n") ||
      file.type === "image/jpeg" && header.startsWith("\xff\xd8\xff") ||
      file.type === "image/webp" && header.startsWith("RIFF") && header.slice(8, 12) === "WEBP";
    if (!matches) return false;
    const bitmap = await createImageBitmap(file);
    const { width, height } = bitmap;
    bitmap.close();
    return width > 0 && height > 0 && width <= 8192 && height <= 8192 && width * height <= 16 * 1024 * 1024;
  } catch {
    return false;
  }
}

function setImage(file?: File) {
  const next = active && file ? URL.createObjectURL(file) : undefined;
  document.documentElement.toggleAttribute("data-mist-image", Boolean(next));
  const style = document.documentElement.style;
  if (active) style.setProperty("--mist-image", next ? 'url("' + next + '")' : "none");
  else style.removeProperty("--mist-image");
  if (imageURL) URL.revokeObjectURL(imageURL);
  imageURL = next;
}

// Finish writes in order, even when the user leaves Mist while decoding a file.
// A late read must never paint a background over a newer selection or another theme.
function updateBackground(next?: File | null, refresh = false): Promise<void> {
  // A remote notification never cancels a local operation. Queue a fresh
  // read after it, and let an explicit choice supersede a late read.
  const ticket = refresh ? revision : ++revision;
  if (!refresh) publish({ ...state, busy: true, error: undefined });
  pending = pending.then(async () => {
    try {
      if (refresh && ticket !== revision) return;
      if (next && !await validBackground(next)) {
        if (ticket === revision) publish({ ...state, busy: false, error: "invalid" });
        return;
      }
      const { file, version, conflict } = await backgroundRecord(next, imageVersion);
      if (next !== undefined && !conflict) {
        imageVersion = version;
        announceBackground();
      }
      // An unchanged version can still need a new URL after leaving Mist or
      // a failed restore. Don't dismiss a failed write merely on focus.
      if (ticket !== revision) return;
      if (refresh && previewVersion === version) {
        if (state.error === "read") publish({ name: state.name, busy: false });
        return;
      }
      if ((next === undefined || conflict) && file != null && !await validBackground(file)) {
        if (ticket === revision) {
          imageVersion = version;
          previewVersion = null;
          setImage();
          publish({ busy: false, damaged: true, error: "restore" });
        }
        return;
      }
      if (ticket !== revision) return;
      setImage(file);
      imageVersion = version;
      previewVersion = version;
      publish({ name: file?.name, busy: false, error: conflict ? "changed" : undefined });
    } catch {
      if (ticket === revision && !(refresh && state.error)) {
        publish({ ...state, busy: false, error: next === undefined ? "read" : "storage" });
      }
    }
  });
  return pending;
}

export function saveGlassBackground(file: File | null): Promise<void> {
  return updateBackground(file);
}

export function setGlassBackgroundActive(enabled: boolean): void {
  if (active === enabled) return;
  active = enabled;
  revision++;
  previewVersion = null;
  setImage();
  publish({ busy: false });
  if (active && "indexedDB" in window) {
    channel = backgroundChannel();
    if (channel) channel.onmessage = refreshBackground;
    window.addEventListener("focus", refreshBackground);
    window.addEventListener("pageshow", refreshBackground);
    void updateBackground();
  } else {
    channel?.close();
    channel = undefined;
    window.removeEventListener("focus", refreshBackground);
    window.removeEventListener("pageshow", refreshBackground);
  }
}
