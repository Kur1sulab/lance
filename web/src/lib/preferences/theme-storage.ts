// Maixu 主题持久化：独立 localStorage key（不与其它产品共用）。
// 首帧脚本（theme-boot.tsx）与运行期写入都只认这一对值：dark / light。
export const MAIXU_THEME_STORAGE_KEY = "maixu.theme";
export const MAIXU_THEMES = ["dark", "light"] as const;
export type MaixuTheme = (typeof MAIXU_THEMES)[number];
export const DEFAULT_MAIXU_THEME: MaixuTheme = "dark";

export function isMaixuTheme(value: unknown): value is MaixuTheme {
  return value === "dark" || value === "light";
}

export function readMaixuTheme(): MaixuTheme {
  if (typeof window === "undefined") return DEFAULT_MAIXU_THEME;
  try {
    const stored = window.localStorage.getItem(MAIXU_THEME_STORAGE_KEY);
    return isMaixuTheme(stored) ? stored : DEFAULT_MAIXU_THEME;
  } catch {
    return DEFAULT_MAIXU_THEME;
  }
}

export function writeMaixuTheme(theme: MaixuTheme): void {
  if (typeof window === "undefined") return;
  try {
    window.localStorage.setItem(MAIXU_THEME_STORAGE_KEY, isMaixuTheme(theme) ? theme : DEFAULT_MAIXU_THEME);
  } catch {
    // localStorage 不可用时保持内存态，不阻塞主题切换。
  }
}