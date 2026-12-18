"use client";

import { ThemeProvider as NextThemesProvider, useTheme } from "next-themes";
import { useEffect } from "react";

import { usePreferencesStore } from "@/stores/preferences/preferences-provider";

function ThemeModeBridge() {
  const themeMode = usePreferencesStore((state) => state.themeMode);
  const isSynced = usePreferencesStore((state) => state.isSynced);
  const setResolvedThemeMode = usePreferencesStore((state) => state.setResolvedThemeMode);
  const { setTheme, resolvedTheme } = useTheme();

  useEffect(() => {
    // Let ThemeBootScript paint the persisted value first; do not overwrite it
    // with the server default before PreferencesStoreProvider reads the DOM.
    if (!isSynced) return;
    if (themeMode === "light" || themeMode === "dark") setTheme(themeMode);
  }, [isSynced, setTheme, themeMode]);

  useEffect(() => {
    if (resolvedTheme === "light" || resolvedTheme === "dark") {
      setResolvedThemeMode(resolvedTheme);
    }
  }, [resolvedTheme, setResolvedThemeMode]);

  return null;
}

export function LanceThemeProvider({ children }: { children: React.ReactNode }) {
  return (
    <NextThemesProvider
      attribute="class"
      defaultTheme="dark"
      enableSystem={false}
      disableTransitionOnChange
      storageKey="maixu.theme"
    >
      <ThemeModeBridge />
      {children}
    </NextThemesProvider>
  );
}
