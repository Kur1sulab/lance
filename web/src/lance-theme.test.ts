import { readFileSync } from "node:fs";

import { describe, expect, it } from "vitest";

const read = (path: string) => readFileSync(`${process.cwd()}/${path}`, "utf8");

describe("Lance paper light theme", () => {
  it("keeps dark as the default and exposes a separate paper token set", () => {
    const config = read("src/lib/preferences/preferences-config.ts");
    const css = read("src/styles/presets/lance.css");

    expect(config).toContain('theme_mode: "dark"');
    expect(css).toContain('[data-theme-mode="light"]');
    expect(css).toContain("--surface-0: #f6f4ef");
    expect(css).toContain("--surface-1: #fbfaf7");
    expect(css).toContain("--ink: #12141a");
    expect(css).toContain("--brand-blue: #1e05e6");
    expect(css).toContain("rgba(18, 20, 26, 0.16)");
    expect(css).toContain("rgba(18, 20, 26, 0.32)");
  });

  it("uses black etch ink on paper and keeps texture scoped to the sidebar or empty states", () => {
    const css = read("src/styles/presets/lance.css");

    expect(css).toContain("stroke='%2312141a' stroke-opacity='.07'");
    expect(css).toContain("fill='%2312141a' fill-opacity='.07'");
    expect(css).toContain(".lance-etch-band");
    expect(css).toContain("background-image: none;");
    expect(css).toContain('[data-slot="sidebar-inner"]');
    expect(css).toContain(".lance-halftone");
  });

  it("keeps the fact graph edge colors theme-aware", () => {
    const graph = read("src/app/(main)/sapper/_components/fact-graph.tsx");

    expect(graph).toContain('stroke: "var(--ink-3)"');
    expect(graph).toContain('stroke: "var(--ink-2)"');
    expect(graph).not.toContain('stroke: "#6b7385"');
    expect(graph).not.toContain('stroke: "#a8b0be"');
  });
});
