import { File as NodeFile } from "node:buffer";
import { act, renderHook } from "@testing-library/react";
import { saveGlassBackground, setGlassBackgroundActive, useGlassBackground } from "./glass-background";

const imageStyle = () => document.documentElement.style.getPropertyValue("--mist-image");
const imageFile = (name: string) => new File([new Uint8Array([0x89, 80, 78, 71, 13, 10, 26, 10])], name, { type: "image/png" });

beforeEach(() => vi.stubGlobal("File", NodeFile));

// jsdom has no IndexedDB or bitmap decoder. Commit changes on completion, not
// on put(), so a failed write can be checked independently of the image URL.
async function setup(initial?: File) {
  const storage = { value: initial, abort: false };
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
          const tx = {
            objectStore: () => ({
              get: () => ({ result: storage.value }),
              put: (file: File) => { next = file; },
              delete: () => { next = undefined; },
            }),
            onabort: vi.fn(),
            oncomplete: vi.fn(),
          };
          queueMicrotask(() => {
            if (storage.abort) tx.onabort();
            else { storage.value = next; tx.oncomplete(); }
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
  await act(() => saveGlassBackground(null));
  expect(document.documentElement).not.toHaveAttribute("data-mist-image");
  expect(revoke).toHaveBeenCalledTimes(3);
  expect(close).toHaveBeenCalledTimes(3);
  expect(imageStyle()).toBe("none");
  expect(storage.value).toBeUndefined();
  expect(result.current.name).toBeUndefined();
});

it("keeps the previous image on bad content, oversized dimensions, and transaction failures", async () => {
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
  expect(imageStyle()).toBe('url("blob:valid.png")');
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
  await act(() => saveGlassBackground(null));
  expect(storage.value).toBeUndefined();
  expect(result.current.error).toBeUndefined();
});
