import { readFileSync } from "node:fs";

import { describe, expect, it } from "vitest";

const read = (path: string) => readFileSync(`${process.cwd()}/${path}`, "utf8");

describe("Maixu Apple Glass theme", () => {
  it("keeps dark as the default and exposes the R6 dark/light token table", () => {
    const config = read("src/lib/preferences/preferences-config.ts");
    const css = read("src/styles/presets/lance.css");

    expect(config).toContain('theme_mode: "dark"');
    expect(css).toContain(':root[data-theme-mode="light"]');
    expect(css).toContain("--glass-bg: #0B0D12");
    expect(css).toContain("--glass-bg: #F6F7F9");
    expect(css).toContain("--glass-panel: rgba(22, 25, 32, 0.68)");
    expect(css).toContain("--glass-panel: rgba(255, 255, 255, 0.72)");
    expect(css).toContain("--glass-text: #F2F4F8");
    expect(css).toContain("--glass-text: #111827");
    expect(css).toContain("--glass-accent: #5AA9FF");
    expect(css).toContain("--glass-accent: #0B5CCC");
  });

  it("uses real glass blur, pure surfaces and 16px panels; no gradients or old wing artifacts", () => {
    const css = `${read("src/styles/presets/lance.css")}\n${read("src/app/globals.css")}`;

    expect(css).toContain("backdrop-filter: blur(20px)");
    expect(css).toContain("--radius-panel: 16px");
    expect(css).toContain("--radius-control: 10px");
    expect(css).toContain("--radius-tag: 8px");
    expect(css).not.toContain("linear-gradient");
    expect(css).not.toContain("radial-gradient");
    expect(css).not.toContain("--fringe-green");
    expect(css).not.toContain("--fringe-red");
    expect(css).not.toContain("--etch-hatch");
    expect(css).not.toContain("--etch-dots");
    expect(css).not.toContain("brand-rule");
  });

  it("keeps the fact graph edge colors theme-aware", () => {
    const graph = read("src/app/(main)/sapper/_components/fact-graph.tsx");

    expect(graph).toContain('stroke: "var(--ink-3)"');
    expect(graph).toContain('stroke: "var(--ink-2)"');
    expect(graph).not.toContain('stroke: "#6b7385"');
    expect(graph).not.toContain('stroke: "#a8b0be"');
  });
});