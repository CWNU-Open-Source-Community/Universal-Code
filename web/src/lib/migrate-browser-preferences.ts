const destinations = [
  "universal-code.theme",
  "universal-code.glass",
  "universal-code.reviewColors",
  "universal-code.locale.v1",
  "universal-code.typography.v1",
  "universal-code.ui-density",
  "universal-code.run-navigation.v1",
];

export function migrateBrowserPreferences(): void {
  let storage: Storage;
  try {
    storage = window.localStorage;
  } catch {
    // Storage may be unavailable in this browser profile.
    return;
  }

  for (const destination of destinations) {
    const key = destination.replace("universal-code.", "prayu.");
    try {
      const value = storage.getItem(key);
      if (value === null) continue;
      const existing = storage.getItem(destination);
      if (existing === null) storage.setItem(destination, value);
      // A newer preference wins. Leave a concurrently changed source for the next launch.
      if (storage.getItem(destination) === (existing ?? value) && storage.getItem(key) === value) {
        storage.removeItem(key);
      }
    } catch {
      // Retry this key at the next launch without blocking other preferences.
    }
  }
}
