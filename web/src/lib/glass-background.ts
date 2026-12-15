import { useSyncExternalStore } from "react";
import { maximumImageBytes } from "../api/image-attachments";

interface GlassBackground {
  name?: string;
  busy: boolean;
  error?: "invalid" | "storage" | "restore";
}

const subscribers = new Set<() => void>();
let state: GlassBackground = { busy: false };
let active = false;
let imageURL: string | undefined;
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

// Store the local file itself. The shared browser-storage-record helper only supports strings.
function backgroundRecord(next?: File | null): Promise<File | undefined> {
  return new Promise((resolve, reject) => {
    const open = indexedDB.open("universal-code.glass-background", 1);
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
        const request = next === undefined ? store.get("background")
          : next === null ? store.delete("background") : store.put(next, "background");
        transaction.onabort = () => reject(transaction.error);
        transaction.oncomplete = () => resolve(next === undefined ? request.result : next ?? undefined);
      } catch (error) {
        reject(error);
      } finally {
        db.close();
      }
    };
  });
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
function updateBackground(next?: File | null): Promise<void> {
  const ticket = ++revision;
  publish({ name: state.name, busy: true });
  pending = pending.then(async () => {
    try {
      const file = next === undefined ? await backgroundRecord() : next;
      if (file != null && !await validBackground(file)) {
        if (ticket === revision) publish({ name: state.name, busy: false, error: next ? "invalid" : "restore" });
        return;
      }
      if (next !== undefined) await backgroundRecord(next);
      if (ticket !== revision) return;
      setImage(file ?? undefined);
      publish({ name: file?.name, busy: false });
    } catch {
      if (ticket === revision) publish({ name: state.name, busy: false, error: "storage" });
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
  setImage();
  publish({ busy: false });
  if (active && "indexedDB" in window) void updateBackground();
}
