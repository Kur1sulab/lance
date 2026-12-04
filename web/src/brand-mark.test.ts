import { existsSync, readFileSync } from "node:fs";

import { describe, expect, it } from "vitest";

// vitest 在 web/ 下跑（jsdom 环境的 import.meta.url 不是 file: 协议），用 cwd 当根。
const webRoot = process.cwd();

function read(rel: string) {
  return readFileSync(`${webRoot}/${rel}`, "utf8");
}

describe("品牌位", () => {
  it("不带 Hermes 的翅膀资源（借手法不借图形，DESIGN-LANGUAGE §1）", () => {
    expect(existsSync(`${webRoot}/public/wing.svg`)).toBe(false);
    expect(existsSync(`${webRoot}/src/components/brand/wing.tsx`)).toBe(false);
  });

  it("globals.css 里只剩字标与套色线，没有 .wing 图形规则", () => {
    const css = read("src/app/globals.css");
    expect(css).toContain(".brand-word");
    expect(css).toContain(".brand-rule");
    expect(css).not.toContain(".wing {");
    expect(css).not.toContain(".wing--");
    expect(css).not.toContain("wing.svg");
  });

  it("侧栏品牌位是 LANCE 字标（data-word 与文本一致），不是图形", () => {
    const sidebar = read("src/app/(main)/_components/sidebar/app-sidebar.tsx");
    expect(sidebar).toContain('className="brand-word text-[20px]"');
    expect(sidebar).toContain('data-word="LANCE"');
    expect(sidebar).not.toContain("components/brand/wing");
    expect(sidebar).not.toContain("<Wing");
  });

  it("登录/初始化页的第二个标志也换成了字标", () => {
    for (const page of ["src/app/(auth)/login/page.tsx", "src/app/(auth)/setup/page.tsx"]) {
      const source = read(page);
      expect(source, page).toContain('data-word="LANCE"');
      expect(source, page).not.toContain("<Wing");
    }
  });
});
