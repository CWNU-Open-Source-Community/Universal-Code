import { useState, useSyncExternalStore } from "react";

export function createAppearanceSetting<T>(read: (current: T | undefined) => T) {
  const applied = new WeakMap<Document, { value: T }>();
  const listeners = new Set<() => void>();
  const latest = () => typeof document === "undefined" ? undefined : applied.get(document);
  function subscribe(listener: () => void) {
    listeners.add(listener);
    return () => { listeners.delete(listener); };
  }

  function useValue() {
    const snapshot = useSyncExternalStore(subscribe, latest, () => undefined);
    // Read the current preview once on mount. React checks for changes between
    // that render and subscription, even for a repeated preference value.
    const [initial] = useState(() => ({ value: read(snapshot?.value), snapshot }));
    return snapshot && snapshot !== initial.snapshot ? snapshot.value : initial.value;
  }

  function publish(value: T) {
    applied.set(document, { value });
    listeners.forEach((notify) => notify());
  }
  return { useValue, publish, current: () => latest()?.value };
}
