import { createContext, useContext, useEffect, useMemo, useState, type ReactNode } from "react";

export type UniversalCodeLocale = "zh-CN" | "en-US";
export type LocaleText = (chinese: string, english: string) => string;

const localeStorageKey = "universal-code.locale.v1";

export function readUniversalCodeLocale(): UniversalCodeLocale {
  if (typeof window === "undefined") return "zh-CN";
  try {
    return window.localStorage.getItem(localeStorageKey) === "en-US" ? "en-US" : "zh-CN";
  } catch {
    return "zh-CN";
  }
}

function applyUniversalCodeLocale(locale: UniversalCodeLocale) {
  document.documentElement.lang = locale;
  document.documentElement.dataset.universalCodeLocale = locale;
}

export function initializeUniversalCodeLocale(): UniversalCodeLocale {
  const locale = readUniversalCodeLocale();
  applyUniversalCodeLocale(locale);
  return locale;
}

type LocaleContextValue = {
  locale: UniversalCodeLocale;
  setLocale: (locale: UniversalCodeLocale) => void;
  t: (chinese: string, english: string) => string;
};

const LocaleContext = createContext<LocaleContextValue>({
  // Production is always wrapped by LocaleProvider and defaults to Chinese.
  // English keeps legacy isolated component tests deterministic when no provider exists.
  locale: "en-US",
  setLocale: () => undefined,
  t: (_chinese, english) => english,
});

export function LocaleProvider({ children }: { children: ReactNode }) {
  const [locale, setCurrentLocale] = useState<UniversalCodeLocale>(readUniversalCodeLocale);
  useEffect(() => applyUniversalCodeLocale(locale), [locale]);
  const value = useMemo<LocaleContextValue>(() => ({
    locale,
    setLocale(next) {
      setCurrentLocale(next);
      // Persist only an explicit choice so a startup fallback cannot mask a failed migration.
      try {
        window.localStorage.setItem(localeStorageKey, next);
      } catch {
        // Language selection remains usable when browser storage is unavailable.
      }
    },
    t: (chinese, english) => locale === "zh-CN" ? chinese : english,
  }), [locale]);
  return <LocaleContext.Provider value={value}>{children}</LocaleContext.Provider>;
}

export function useLocale(): LocaleContextValue {
  return useContext(LocaleContext);
}
