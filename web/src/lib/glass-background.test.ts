import { File as NodeFile } from "node:buffer";
import { act, renderHook } from "@testing-library/react";
import { saveGlassBackground, setGlassBackgroundActive, useGlassBackground } from "./glass-background";

const imageStyle = () => document.documentElement.style.getPropertyValue("--mist-image");
const imageFile = (name: string) => new File([new Uint8Array([0x89, 80, 78, 71, 13, 10, 26, 10])], name, { type: "image/png" });

beforeEach(() => vi.stubGlobal("File", NodeFile));

// jsdom has no IndexedDB or bitmap decoder. Commit changes on completion, not
// on put(), so a failed write can be checked independently of the image URL.
async function setup(initial?: File) {
  const storage = { value: initial, version: undefined as string | undefined, abort: false };
  const close = vi.fn();
  const decode = vi.fn().mockResolvedValue({ width: 1024, height: 640, close });
  const revoke = vi.fn();
  vi.stubGlobal("createImageBitmap", decode);
  vi.stubGlobal("URL", class extends URL {
    static createObjectURL = vi.fn((file: Blob) => "blob:" + (file as File).name);
    static revokeObjectURL = revoke;
  });
  vi.stubGlobal("indexedDB", {
    open() {
      const db = {
        close: vi.fn(),
        transaction() {
          let next = storage.value;
          let version = storage.version;
          const reads: Array<{ onsuccess?: () => void }> = [];
          const tx = {
            objectStore: () => ({
              get: (key: string) => {
                const request = { result: key === "background" ? storage.value : storage.version, onsuccess: undefined };
                reads.push(request);
                return request;
              },
              put: (value: File | string, key: string) => {
                if (key === "background") next = value as File;
                else version = value as string;
              },
              delete: (key: string) => {
                if (key === "background") next = undefined;
                else version = undefined;
              },
            }),
            onabort: vi.fn(),
            oncomplete: vi.fn(),
          };
          queueMicrotask(() => {
            for (const read of reads) read.onsuccess?.();
            if (storage.abort) tx.onabort();
            else { storage.value = next; storage.version = version; tx.oncomplete(); }
          });
          return tx;
        },
      };
      const open = { result: db, onsuccess: vi.fn() };
      queueMicrotask(() => open.onsuccess());
      return open;
    },
  });
  const { result } = renderHook(useGlassBackground);
  await act(async () => setGlassBackgroundActive(true));
  return { result, storage, decode, close, revoke };
}

afterEach(() => {
  act(() => setGlassBackgroundActive(false));
  vi.unstubAllGlobals();
});

it("restores a local file and releases each prior URL when replacing, leaving or clearing", async () => {
  const { result, storage, close, revoke } = await setup(imageFile("first.png"));
  expect(document.documentElement).toHaveAttribute("data-mist-image");
  expect(imageStyle()).toBe('url("blob:first.png")');
  expect(result.current.name).toBe("first.png");
  const replacement = imageFile("second.png");
  await act(() => saveGlassBackground(replacement));
  expect(revoke).toHaveBeenCalledWith("blob:first.png");
  expect(storage.value).toEqual(replacement);
  expect(imageStyle()).toBe('url("blob:second.png")');
  act(() => setGlassBackgroundActive(false));
  expect(revoke).toHaveBeenCalledWith("blob:second.png");
  expect(document.documentElement).not.toHaveAttribute("data-mist-image");
  expect(imageStyle()).toBe("");
  await act(async () => setGlassBackgroundActive(true));
  expect(result.current.name).toBe("second.png");
  expect(document.documentElement).toHaveAttribute("data-mist-image");
  const replaced = storage.version;
  await act(() => saveGlassBackground(null));
  expect(document.documentElement).not.toHaveAttribute("data-mist-image");
  expect(revoke).toHaveBeenCalledTimes(3);
  expect(close).toHaveBeenCalledTimes(3);
  expect(imageStyle()).toBe("none");
  expect(storage.value).toBeUndefined();
  expect(storage.version).toBeTruthy();
  expect(storage.version).not.toBe(replaced);
  expect(result.current.name).toBeUndefined();
});

it("does not undo another window's removal while the first selection is decoding", async () => {
  const { result, storage, decode, close } = await setup();
  decode.mockImplementationOnce(async () => {
    // Another window selected and removed a file. Both snapshots have no image.
    storage.version = "other-removal";
    return { width: 32, height: 32, close };
  });
  await act(() => saveGlassBackground(imageFile("late.png")));
  expect(storage.value).toBeUndefined();
  expect(storage.version).toBe("other-removal");
  expect(result.current).toMatchObject({ busy: false, error: "changed" });
  expect(URL.createObjectURL).not.toHaveBeenCalled();
  await act(async () => { window.dispatchEvent(new Event("focus")); });
  expect(result.current.error).toBe("changed");

  await act(() => saveGlassBackground(imageFile("retry.png")));
  expect(result.current.name).toBe("retry.png");
  await act(() => saveGlassBackground(null));
  expect(storage.value).toBeUndefined();
  expect(storage.version).toBeTruthy();
  expect(storage.version).not.toBe("other-removal");
  act(() => setGlassBackgroundActive(false));
  await act(async () => setGlassBackgroundActive(true));
  expect(result.current).toEqual({ busy: false });
  expect(imageStyle()).toBe("none");
});

it("keeps the previous image on bad content, oversized dimensions, and transaction failures", async () => {
  const postMessage = vi.fn();
  vi.stubGlobal("BroadcastChannel", class { postMessage = postMessage; close = vi.fn(); });
  const previous = imageFile("valid.png");
  const { result, storage, decode, close, revoke } = await setup(previous);
  const invalid = new File(["<svg/>"], "unsupported.svg", { type: "image/svg+xml" });
  const large = new File([new Uint8Array(5 * 1024 * 1024 + 1)], "large.png", { type: "image/png" });
  const renamed = new File(["GIF89a"], "renamed.png", { type: "image/png" });
  for (const file of [invalid, large, renamed]) {
    await act(() => saveGlassBackground(file));
    expect(result.current.error).toBe("invalid");
  }
  expect(decode).toHaveBeenCalledOnce();
  decode.mockRejectedValueOnce(new Error("Unreadable"))
    .mockResolvedValueOnce({ width: 8193, height: 1, close })
    .mockResolvedValueOnce({ width: 6000, height: 4000, close });
  for (const name of ["broken.png", "wide.png", "large.png"]) {
    await act(() => saveGlassBackground(imageFile(name)));
    expect(result.current.error).toBe("invalid");
  }
  expect(close).toHaveBeenCalledTimes(3);
  storage.abort = true;
  await act(() => saveGlassBackground(imageFile("new.png")));
  expect(result.current.error).toBe("storage");
  await act(() => saveGlassBackground(null));
  expect(result.current.error).toBe("storage");
  expect(storage.value).toBe(previous);
  expect(storage.version).toBeUndefined();
  expect(postMessage).not.toHaveBeenCalled();
  expect(imageStyle()).toBe('url("blob:valid.png")');
  expect(revoke).not.toHaveBeenCalled();
});

it.each(["remove", "replace"])("does not %s a newer file committed in another window", async (action) => {
  const { result, storage, revoke } = await setup();
  await act(() => saveGlassBackground(imageFile("scene.png")));
  expect(storage.version).toBeTruthy();
  const other = imageFile("scene.png");
  storage.value = other;
  storage.version = "another-window";
  await act(() => saveGlassBackground(action === "remove" ? null : imageFile("replacement.png")));
  expect(storage.value).toBe(other);
  expect(storage.version).toBe("another-window");
  expect(result.current).toMatchObject({ name: other.name, busy: false, error: "changed" });
  expect(URL.createObjectURL).toHaveBeenLastCalledWith(other);
  expect(revoke).toHaveBeenCalledTimes(1);
  await act(() => saveGlassBackground(null));
  expect(storage.value).toBeUndefined();
  expect(storage.version).toBeTruthy();
  expect(storage.version).not.toBe("another-window");
  expect(result.current.error).toBeUndefined();
});

it("refreshes committed versions on focus without leaking URLs or decoding an unchanged image", async () => {
  const { result, storage, decode, revoke } = await setup(imageFile("original.png"));
  const focus = () => act(async () => { window.dispatchEvent(new Event("focus")); });
  await focus();
  expect(decode).toHaveBeenCalledOnce();
  storage.value = imageFile("new.png");
  storage.version = "remote";
  await focus();
  expect(imageStyle()).toBe('url("blob:new.png")');
  expect(result.current.name).toBe("new.png");
  expect(revoke).toHaveBeenCalledWith("blob:original.png");
  storage.value = undefined;
  storage.version = undefined;
  await focus();
  expect(imageStyle()).toBe("none");
  expect(result.current.name).toBeUndefined();
  expect(revoke).toHaveBeenCalledWith("blob:new.png");
  act(() => setGlassBackgroundActive(false));
  storage.value = imageFile("inactive.png");
  await focus();
  expect(decode).toHaveBeenCalledTimes(2);
});

it("restores the same version on focus after an interrupted read on return to Mist", async () => {
  const { result, storage, revoke } = await setup();
  await act(() => saveGlassBackground(imageFile("saved.png")));
  act(() => setGlassBackgroundActive(false));
  expect(revoke).toHaveBeenCalledOnce();
  storage.abort = true;
  await act(async () => setGlassBackgroundActive(true));
  expect(result.current.error).toBe("read");
  expect(imageStyle()).toBe("none");
  storage.abort = false;
  await act(async () => { window.dispatchEvent(new Event("focus")); });
  expect(result.current.error).toBeUndefined();
  expect(result.current.name).toBe("saved.png");
  expect(imageStyle()).toBe('url("blob:saved.png")');
});

it("notices a legacy window writing only the file after a removal", async () => {
  const { result, storage } = await setup(imageFile("original.png"));
  await act(() => saveGlassBackground(null));
  storage.value = imageFile("legacy.png");
  await act(async () => { window.dispatchEvent(new Event("focus")); });
  expect(result.current.name).toBe("legacy.png");
  expect(imageStyle()).toBe('url("blob:legacy.png")');
  storage.value = undefined;
  await act(() => saveGlassBackground(imageFile("stale.png")));
  expect(result.current.error).toBe("changed");
  expect(storage.value).toBeUndefined();
  expect(imageStyle()).toBe("none");
});

it("clears a failed read on refresh but retains a failed write and the unchanged preview", async () => {
  const { result, storage, decode, revoke } = await setup(imageFile("previous.png"));
  const focus = () => act(async () => { window.dispatchEvent(new Event("focus")); });
  storage.abort = true;
  await focus();
  expect(result.current.error).toBe("read");
  storage.abort = false;
  await focus();
  expect(result.current.error).toBeUndefined();
  storage.abort = true;
  await act(() => saveGlassBackground(null));
  storage.abort = false;
  await focus();
  expect(result.current.error).toBe("storage");
  expect(result.current.name).toBe("previous.png");
  expect(decode).toHaveBeenCalledOnce();
  expect(revoke).not.toHaveBeenCalled();
});

it("never publishes a stale URL when a write finishes after leaving Mist", async () => {
  const { result, storage } = await setup();
  await act(async () => {
    const operation = saveGlassBackground(imageFile("late.png"));
    setGlassBackgroundActive(false);
    await operation;
  });
  expect(storage.value?.name).toBe("late.png");
  expect(document.documentElement).not.toHaveAttribute("data-mist-image");
  expect(URL.createObjectURL).not.toHaveBeenCalled();
  expect(imageStyle()).toBe("");
  await act(async () => setGlassBackgroundActive(true));
  expect(result.current.name).toBe("late.png");
  expect(imageStyle()).toBe('url("blob:late.png")');
});

it("rejects non-file records and allows a damaged background to be removed", async () => {
  const { result, storage } = await setup("https://example.invalid/image.png" as unknown as File);
  expect(result.current.error).toBe("restore");
  expect(URL.createObjectURL).not.toHaveBeenCalled();
  storage.abort = true;
  await act(() => saveGlassBackground(null));
  expect(result.current).toMatchObject({ damaged: true, busy: false, error: "storage" });
  storage.abort = false;
  await act(() => saveGlassBackground(null));
  expect(storage.value).toBeUndefined();
  expect(result.current.error).toBeUndefined();
  expect(result.current.damaged).toBeFalsy();
});
