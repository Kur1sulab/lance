import { existsSync, readFileSync } from "node:fs";

import { describe, expect, it } from "vitest";

// vitest 在 web/ 下跑（jsdom 环境的 import.meta.url 不是 file: 协议），用 cwd 当根。
const webRoot = process.cwd();

function read(rel: string) {
  return readFileSync(`${webRoot}/${rel}`, "utf8");
}

describe("品牌位（Apple Glass / Maixu）", () => {
  it("不带 Hermes 的翅膀资源或旧图形资产", () => {
    expect(existsSync(`${webRoot}/public/wing.svg`)).toBe(false);
    expect(existsSync(`${webRoot}/src/components/brand/wing.tsx`)).toBe(false);
    expect(existsSync(`${webRoot}/public/logo.svg`)).toBe(false);
    expect(existsSync(`${webRoot}/public/logo.png`)).toBe(false);
  });

  it("globals.css 只有 Apple Glass 文本字标，没有 Wing/artex 套色或 brand-rule", () => {
    const css = read("src/app/globals.css");
    const preset = read("src/styles/presets/lance.css");
    const all = `${css}\n${preset}`;

    expect(css).toContain(".brand-word");
    expect(css).toContain("backdrop-filter: blur(20px)");
    expect(all).not.toMatch(/--wing-/);
    expect(all).not.toMatch(/\.wing\b/);
    expect(all).not.toContain("wing.svg");
    expect(all).not.toContain("brand-rule");
    expect(all).not.toContain("--fringe-green");
    expect(all).not.toContain("--fringe-red");
    expect(all).not.toContain("linear-gradient");
  });

  it("侧栏品牌位是 MAIXU / 脉序 文本字标，不是图形也不是旧名", () => {
    const sidebar = read("src/app/(main)/_components/sidebar/app-sidebar.tsx");
    expect(sidebar).toContain('className="brand-word text-[20px]"');
    expect(sidebar).toContain('data-word="MAIXU"');
    expect(sidebar).toContain("MAIXU");
    expect(sidebar).toContain("脉序");
    expect(sidebar).not.toContain('data-word="LANCE"');
    expect(sidebar).not.toContain("brand-rule");
    expect(sidebar).not.toContain("components/brand/wing");
    expect(sidebar).not.toContain("<Wing");
  });

  it("登录/初始化页的品牌位也换成 MAIXU / 脉序 字标", () => {
    for (const page of ["src/app/(auth)/login/page.tsx", "src/app/(auth)/setup/page.tsx"]) {
      const source = read(page);
      expect(source, page).toContain("MAIXU");
      expect(source, page).toContain("脉序");
      expect(source, page).not.toContain('data-word="LANCE"');
      expect(source, page).not.toContain("<Wing");
      expect(source, page).not.toContain("brand-rule");
    }
  });
});
