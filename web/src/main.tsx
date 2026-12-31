import "./lib/webview-runtime";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import App from "./App";
import { initializeUniversalCodeAppearance } from "./lib/appearance";
import { installDesktopNavigationGuard } from "./lib/desktop-navigation";
import { initializeUniversalCodeLocale, LocaleProvider } from "./lib/locale";
import { migrateBrowserPreferences } from "./lib/migrate-browser-preferences";
import "@fontsource-variable/jetbrains-mono";
import "./styles.css";

installDesktopNavigationGuard();
migrateBrowserPreferences();
initializeUniversalCodeAppearance();
initializeUniversalCodeLocale();

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: 1,
      refetchOnWindowFocus: false,
      staleTime: 5_000,
    },
  },
});

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <LocaleProvider><App /></LocaleProvider>
    </QueryClientProvider>
  </StrictMode>,
);
