import { initializeUniversalCodeAppearance } from "./appearance";
import { applyTypography, defaultTypography, normalizeTypography, readTypography, saveTypography, typographyStorageKey } from "./typography";

afterEach(() => {
  localStorage.removeItem(typographyStorageKey);
  document.documentElement.style.removeProperty("--universal-code-message-size");
  document.documentElement.style.removeProperty("--universal-code-code-size");
  vi.restoreAllMocks();
});

it("restores saved sizes during appearance initialization and uses the desktop reading scale for new settings", () => {
  expect(readTypography()).toEqual({ messageSize: 16, codeSize: 15 });
  initializeUniversalCodeAppearance();
  expect(document.documentElement.style.getPropertyValue("--universal-code-message-size")).toBe("16px");
  expect(document.documentElement.style.getPropertyValue("--universal-code-code-size")).toBe("15px");
  saveTypography({ messageSize: 20, codeSize: 18 });
  document.documentElement.style.removeProperty("--universal-code-message-size");
  document.documentElement.style.removeProperty("--universal-code-code-size");
  initializeUniversalCodeAppearance();
  expect(readTypography()).toEqual({ messageSize: 20, codeSize: 18 });
  expect(document.documentElement.style.getPropertyValue("--universal-code-message-size")).toBe("20px");
  expect(document.documentElement.style.getPropertyValue("--universal-code-code-size")).toBe("18px");
});

it("bounds persisted sizes to whole pixels and rejects non-numeric values", () => {
  expect(normalizeTypography({ messageSize: 1000, codeSize: -10 })).toEqual({ messageSize: 24, codeSize: 10 });
  expect(normalizeTypography({ messageSize: 12.6, codeSize: 23.8 })).toEqual({ messageSize: 13, codeSize: 24 });
  for (const value of [null, [], "20", { messageSize: "24px", codeSize: null }, { messageSize: NaN, codeSize: Infinity }]) {
    expect(normalizeTypography(value)).toEqual(defaultTypography);
  }
  localStorage.setItem(typographyStorageKey, "broken json");
  expect(readTypography()).toEqual(defaultTypography);
});

it("does not apply an unsaved change when persistence fails", () => {
  applyTypography({ messageSize: 18, codeSize: 16 });
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new DOMException("Storage unavailable"); });
  expect(() => saveTypography({ messageSize: 24, codeSize: 24 })).toThrow();
  expect(document.documentElement.style.getPropertyValue("--universal-code-message-size")).toBe("18px");
  expect(document.documentElement.style.getPropertyValue("--universal-code-code-size")).toBe("16px");
});
