import { render } from "@testing-library/react";
import { initializeUniversalCodeAppearance, readUniversalCodeGlassSettings, readUniversalCodeReviewColors } from "./appearance";
import { initializeUniversalCodeLocale, LocaleProvider } from "./locale";
import { migrateBrowserPreferences } from "./migrate-browser-preferences";
import { readRunNavigationMode } from "./run-navigation";
import { readDensity } from "./ui-density";

const oldKey = (key: string) => "prayu." + key.slice("universal-code.".length);

beforeEach(() => localStorage.clear());

it("moves preferences before startup without changing their values or unrelated keys", () => {
  const preferences = {
    "universal-code.theme": "glass",
    "universal-code.glass": '{"blur": 7.5, "frost": 37}',
    "universal-code.reviewColors": '{"glass":{"add":"#114433"}}',
    "universal-code.locale.v1": "en-US",
    "universal-code.typography.v1": '{"messageSize": 18, "codeSize": 17}',
    "universal-code.ui-density": "compact",
    "universal-code.run-navigation.v1": "diagnostic",
  };
  for (const [key, value] of Object.entries(preferences)) localStorage.setItem(oldKey(key), value);
  localStorage.setItem("other.prayu.theme", "dark");
  localStorage.setItem("prayu.unknown", "keep");

  migrateBrowserPreferences();
  initializeUniversalCodeAppearance();
  expect(initializeUniversalCodeLocale()).toBe("en-US");
  expect(document.documentElement.dataset.universalCodeTheme).toBe("glass");
  expect(document.documentElement.style.getPropertyValue("--universal-code-message-size")).toBe("18px");
  expect(readUniversalCodeGlassSettings().opacity).toBe(20);
  expect(readUniversalCodeReviewColors().glass.add).toBe("#114433");
  expect(readDensity()).toBe("compact");
  expect(readRunNavigationMode()).toBe("diagnostic");
  for (const [key, value] of Object.entries(preferences)) {
    expect(localStorage.getItem(key)).toBe(value);
    expect(localStorage.getItem(oldKey(key))).toBeNull();
  }
  expect(localStorage.getItem("other.prayu.theme")).toBe("dark");
  expect(localStorage.getItem("prayu.unknown")).toBe("keep");
  expect(localStorage.getItem("universal-code.unknown")).toBeNull();

  const writes = vi.spyOn(Storage.prototype, "setItem");
  migrateBrowserPreferences();
  expect(writes).not.toHaveBeenCalled();
});

it("preserves an existing destination, including an empty string", () => {
  localStorage.setItem("prayu.theme", "dark");
  localStorage.setItem("universal-code.theme", "light");
  localStorage.setItem("prayu.glass", "{}");
  localStorage.setItem("universal-code.glass", "");
  migrateBrowserPreferences();
  expect(localStorage.getItem("universal-code.theme")).toBe("light");
  expect(localStorage.getItem("universal-code.glass")).toBe("");
  expect(localStorage.getItem("prayu.theme")).toBeNull();
  expect(localStorage.getItem("prayu.glass")).toBeNull();
});

it("does not persist a default language over a failed migration and retries on launch", () => {
  const oldLocale = oldKey("universal-code.locale.v1");
  localStorage.setItem(oldLocale, "en-US");
  localStorage.setItem("prayu.theme", "light");
  const write = Storage.prototype.setItem;
  const stub = vi.spyOn(Storage.prototype, "setItem").mockImplementation(function (this: Storage, key, value) {
    if (key === "universal-code.locale.v1") throw new DOMException("Storage full", "QuotaExceededError");
    write.call(this, key, value);
  });
  migrateBrowserPreferences();
  stub.mockRestore();
  expect(initializeUniversalCodeLocale()).toBe("zh-CN");
  render(<LocaleProvider><div /></LocaleProvider>);
  expect(localStorage.getItem(oldLocale)).toBe("en-US");
  expect(localStorage.getItem("universal-code.locale.v1")).toBeNull();
  expect(localStorage.getItem("universal-code.theme")).toBe("light");

  migrateBrowserPreferences();
  expect(initializeUniversalCodeLocale()).toBe("en-US");
  expect(localStorage.getItem(oldLocale)).toBeNull();
});

it("requires a verified copy and retries interrupted cleanup", () => {
  localStorage.setItem("prayu.theme", "dark");
  vi.spyOn(Storage.prototype, "setItem").mockImplementationOnce(() => undefined);
  migrateBrowserPreferences();
  expect(localStorage.getItem("prayu.theme")).toBe("dark");
  expect(localStorage.getItem("universal-code.theme")).toBeNull();

  vi.spyOn(Storage.prototype, "removeItem").mockImplementationOnce(() => { throw new Error("denied"); });
  migrateBrowserPreferences();
  expect(localStorage.getItem("prayu.theme")).toBe("dark");
  expect(localStorage.getItem("universal-code.theme")).toBe("dark");
  localStorage.setItem("universal-code.theme", "light");
  migrateBrowserPreferences();
  expect(localStorage.getItem("prayu.theme")).toBeNull();
  expect(localStorage.getItem("universal-code.theme")).toBe("light");
});

it("starts even when access to local storage is denied", () => {
  vi.spyOn(window, "localStorage", "get").mockImplementationOnce(() => { throw new Error("denied"); });
  expect(migrateBrowserPreferences).not.toThrow();
});
