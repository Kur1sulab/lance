import { execFileSync } from "node:child_process";
import { existsSync, readdirSync, readFileSync } from "node:fs";
import { relative, resolve } from "node:path";

import { describe, expect, it } from "vitest";

import { MAIXU_THEME_STORAGE_KEY, readMaixuTheme, writeMaixuTheme } from "./lib/preferences/theme-storage";

const read = (rel: string) => readFileSync(resolve(process.cwd(), rel), "utf8");
const exists = (rel: string) => existsSync(resolve(process.cwd(), rel));

// 旧展示名（英文 Lance / 原中文名）在 src 里的合法落点：只允许技术兼容标识。
// 每条都钉到具体代码片段，避免「整文件豁免」把新冒出来的用户可见文案放过去。
const OLD_BRAND_TECH_ALLOWLIST: Array<{ file: string; pattern: RegExp; why: string }> = [
  { file: "src/app/(auth)/login/page.tsx", pattern: /api\.login\("Lance"/, why: "认证用户名" },
  { file: "src/app/(auth)/login/page.tsx", pattern: /value="Lance"/, why: "认证用户名字段" },
  { file: "src/hooks/use-current-user.ts", pattern: /name: "Lance", username: "Lance"/, why: "认证用户名兜底" },
  { file: "src/lib/auth.ts", pattern: /payload\.sub \?\? "Lance"/, why: "认证用户名兜底" },
  { file: "src/lib/mock/data.ts", pattern: /User-Agent: Lance-worker\/1\.0/, why: "worker UA 技术标识" },
];

const OLD_BRAND = /(?<![A-Za-z])Lance(?![A-Za-z])|朗基努斯/;

function walkSrc(dir: string, out: string[] = []): string[] {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = `${dir}/${entry.name}`;
    if (entry.isDirectory()) {
      walkSrc(full, out);
    } else if (/\.(ts|tsx|css|svg)$/.test(entry.name) && !/\.test\.(ts|tsx)$/.test(entry.name)) {
      out.push(full);
    }
  }
  return out;
}

describe("Maixu Apple Glass visual contract", () => {
  it("removes Wing/artex brand assets and fringe color rules", () => {
    expect(exists("public/wing.svg")).toBe(false);
    expect(exists("src/components/brand/wing.tsx")).toBe(false);
    expect(exists("public/logo.svg")).toBe(false);
    expect(exists("public/logo.png")).toBe(false);
    expect(exists("public/favicon.ico")).toBe(false);

    const globals = read("src/app/globals.css");
    const preset = read("src/styles/presets/lance.css");
    const css = `${globals}\n${preset}`;

    expect(css).not.toMatch(/--wing-/);
    expect(css).not.toMatch(/\.wing\b/);
    expect(css).not.toMatch(/wing\.svg/);
    expect(css).not.toContain("brand-rule");
    expect(css).not.toContain("--fringe-green");
    expect(css).not.toContain("--fringe-red");
    expect(css).not.toContain("--etch-hatch");
    expect(css).not.toContain("--etch-dots");
    expect(css).not.toContain("linear-gradient");
    expect(css).not.toContain("radial-gradient");
  });

  it("defines the R6 dark/light glass tokens, real blur and 16px panels", () => {
    const preset = read("src/styles/presets/lance.css");
    const globals = read("src/app/globals.css");
    const css = `${preset}\n${globals}`;

    for (const token of [
      "--glass-bg: #0B0D12",
      "--glass-panel: rgba(22, 25, 32, 0.68)",
      "--glass-panel-strong: rgba(28, 32, 41, 0.82)",
      "--glass-panel-solid: #171B24",
      "--glass-line: rgba(242, 244, 248, 0.14)",
      "--glass-line-strong: rgba(242, 244, 248, 0.28)",
      "--glass-text: #F2F4F8",
      "--glass-muted: #A8B0BE",
      "--glass-faint: #7B8492",
      "--glass-accent: #5AA9FF",
      "--glass-accent-hover: #8BC4FF",
      "--glass-inverse-text: #FFFFFF",
    ]) {
      expect(css, token).toContain(token);
    }
    for (const token of [
      "--glass-bg: #F6F7F9",
      "--glass-panel: rgba(255, 255, 255, 0.72)",
      "--glass-panel-strong: rgba(255, 255, 255, 0.90)",
      "--glass-panel-solid: #FFFFFF",
      "--glass-line: rgba(17, 24, 39, 0.16)",
      "--glass-line-strong: rgba(17, 24, 39, 0.30)",
      "--glass-text: #111827",
      "--glass-muted: #4B5563",
      "--glass-faint: #5B6472",
      "--glass-accent: #0B5CCC",
      "--glass-accent-hover: #08479D",
      "--glass-inverse-text: #FFFFFF",
    ]) {
      expect(css.replace(/\s+/g, " "), token).toContain(token.replace(/\s+/g, " "));
    }
    expect(css).toContain("backdrop-filter: blur(20px)");
    expect(css).toMatch(/--radius-panel:\s*16px/);
    expect(css).toMatch(/--radius-control:\s*10px/);
    expect(css).toMatch(/--radius-tag:\s*8px/);
    expect(css).toContain('[data-slot="card"]');
  });

  it("uses MAIXU / 脉序 text wordmark in sidebar and auth entries", () => {
    const sidebar = read("src/app/(main)/_components/sidebar/app-sidebar.tsx");
    const login = read("src/app/(auth)/login/page.tsx");
    const setup = read("src/app/(auth)/setup/page.tsx");
    const external = read("src/app/(external)/page.tsx");

    expect(sidebar).toContain('data-word="MAIXU"');
    expect(sidebar).toContain("MAIXU");
    expect(sidebar).toContain("脉序");
    expect(sidebar).not.toContain('data-word="LANCE"');
    expect(sidebar).not.toContain("brand-rule");

    expect(login).toContain("MAIXU");
    expect(login).toContain("脉序");
    expect(login).not.toContain('data-word="LANCE"');
    expect(setup).toContain("MAIXU");
    expect(setup).toContain("脉序");
    expect(setup).not.toContain('data-word="LANCE"');

    // 品牌门面也不得再用旧楔形标志 / 红色机甲套色。
    expect(external).toContain("MAIXU");
    expect(external).toContain("脉序");
    expect(external).not.toContain("MARK_R");
    expect(external).not.toContain("lp-red");
    expect(external).not.toContain("linear-gradient");
    expect(external).not.toContain("clip-path");
  });

  it("uses Maixu page metadata and a version single source", () => {
    const config = read("src/config/app-config.ts");
    const external = read("src/app/(external)/page.tsx");
    const login = read("src/app/(auth)/login/page.tsx");

    expect(config).toContain('export const BRAND = "Maixu"');
    expect(config).toContain('export const BRAND_DISPLAY = "脉序"');
    expect(config).not.toContain("朗基努斯");
    expect(external).toContain("APP_CONFIG.version");
    expect(external).not.toContain('const VERSION = "2.2.0"');
    expect(login).toContain("APP_CONFIG.version");
  });

  it("persists theme in a product-owned localStorage key with a first-frame script", () => {
    const boot = read("src/scripts/theme-boot.tsx");
    const provider = read("src/stores/preferences/lance-theme-provider.tsx");
    const config = read("src/lib/preferences/preferences-config.ts");
    const themeStorage = read("src/lib/preferences/theme-storage.ts");
    const themeOptions = read("src/lib/preferences/theme.ts");

    expect(config).toContain('theme_mode: "dark"');
    expect(themeStorage).toContain('"maixu.theme"');
    expect(boot).toContain("maixu.theme");
    expect(boot).toContain("localStorage");
    expect(boot).toContain('setAttribute("data-theme"');
    expect(provider).toContain('storageKey="maixu.theme"');
    expect(provider).toContain('defaultTheme="dark"');
    expect(themeStorage).toContain("writeMaixuTheme");
    expect(themeOptions).not.toContain("Lance 机甲");
    expect(themeOptions).toContain("Maixu Glass");
  });

  it("switches the independent orchestrator UI to Maixu text brand and glass themes", () => {
    const html = read("../orchestrator/internal/web/ui/index.html");

    expect(html).toContain("<title>脉序 Maixu");
    expect(html).toContain("MAIXU");
    expect(html).toContain("脉序");
    expect(html).toContain("--glass-bg: #0B0D12");
    expect(html).toContain("--glass-bg: #F6F7F9");
    expect(html).toContain("backdrop-filter:blur(20px)");
    expect(html).toContain("maixu.theme");
    expect(html).toContain('data-theme="dark"');
    expect(html).not.toContain("linear-gradient");
    expect(html).not.toContain("--lp-red");
    expect(html).not.toContain('<div class="logo">L</div>');
  });

  it("round-trips the theme in its own localStorage key with dark as fallback", () => {
    localStorage.clear();
    expect(MAIXU_THEME_STORAGE_KEY).toBe("maixu.theme");
    expect(readMaixuTheme()).toBe("dark");

    writeMaixuTheme("light");
    expect(localStorage.getItem("maixu.theme")).toBe("light");
    expect(readMaixuTheme()).toBe("light");

    localStorage.setItem("maixu.theme", "sepia-ish");
    expect(readMaixuTheme()).toBe("dark");
  });

  it("keeps only Maixu Glass after running npm run generate:presets", () => {
    expect(exists("src/styles/presets/brutalist.css")).toBe(false);
    expect(exists("src/styles/presets/soft-pop.css")).toBe(false);
    expect(exists("src/styles/presets/tangerine.css")).toBe(false);

    const themePath = resolve(process.cwd(), "src/lib/preferences/theme.ts");
    const before = readFileSync(themePath, "utf8");
    execFileSync("npm", ["run", "generate:presets"], {
      cwd: process.cwd(),
      stdio: "pipe",
      timeout: 120000,
    });
    const after = readFileSync(themePath, "utf8");

    expect(after).toBe(before);
    expect(after).toMatch(/"label": "Maixu Glass"/);
    expect(after).toMatch(/"value": "lance"/);
    expect(after).not.toMatch(/Brutalist|Soft Pop|Tangerine/);
    expect(after).not.toContain('"default"');
    expect(after.match(/"value":/g)?.length).toBe(1);
  });

  it("updates user-visible message brand to Maixu per locale, while keeping auth username Lance", () => {
    for (const locale of ["zh", "en", "es", "ja"] as const) {
      const messages = JSON.parse(read(`messages/${locale}.json`)) as Record<string, unknown>;
      const oldBrandHits: string[] = [];
      const walk = (node: unknown, path: string) => {
        if (typeof node === "string") {
          if (/(?<![A-Za-z])Lance(?![A-Za-z])|朗基努斯/.test(node)) oldBrandHits.push(path);
          return;
        }
        if (node && typeof node === "object") {
          for (const [key, value] of Object.entries(node)) {
            walk(value, path ? `${path}.${key}` : key);
          }
        }
      };
      walk(messages, "");

      expect(oldBrandHits, locale).toEqual(["changePasswordDialog.description"]);
      const auth = messages.auth as { login: { welcome: string }; terms: { title: string }; setup: { desc: string } };
      expect(auth.login.welcome, locale).toContain("Maixu");
      expect(auth.setup.desc, locale).toContain("Maixu");
      expect(auth.terms.title, locale).toContain("Maixu");
      const changePassword = messages.changePasswordDialog as { description: string };
      expect(changePassword.description, locale).toContain("<b>Lance</b>");

      const sapper = messages.sapper as { timeline?: { title?: string } };
      expect(sapper.timeline?.title, locale).toBeTruthy();
    }
  });

  it("uses Maixu display brand in visible orchestrator output, prompts and READMEs while keeping CLI lance", () => {
    const orchMain = read("../orchestrator/main.go");
    const rootReadme = read("../README.md");
    const orchReadme = read("../orchestrator/README.md");
    const prompt = read("../server/pentest_prompt.go");

    expect(orchMain).toContain("脉序 Maixu v%s");
    expect(orchMain).not.toContain("朗基努斯 · Lance");
    expect(orchMain).toContain("lance next");
    expect(prompt).not.toContain("朗基努斯");
    expect(prompt).toContain("「脉序」");
    expect(rootReadme).toContain("# 脉序 Maixu");
    expect(rootReadme).not.toContain("# 朗基努斯 · Lance");
    expect(rootReadme).toContain("`Lance`");
    expect(rootReadme).toContain("LANCE_ADMIN_PASSWORD");
    expect(orchReadme).toContain("# 脉序 Maixu");
    expect(orchReadme).toContain("`lance");
  });

  it("keeps src user-visible strings on Maixu/脉序 and allows only technical Lance identifiers", () => {
    const files = walkSrc(resolve(process.cwd(), "src"));
    expect(files.length).toBeGreaterThan(50);

    const offenders: string[] = [];
    for (const file of files) {
      const rel = relative(process.cwd(), file).split("\\").join("/");
      const lines = readFileSync(file, "utf8").split("\n");
      lines.forEach((line, index) => {
        if (!OLD_BRAND.test(line)) return;
        const trimmed = line.trim();
        // 注释是历史/说明，不是用户可见文案。
        if (
          trimmed.startsWith("//") ||
          trimmed.startsWith("*") ||
          trimmed.startsWith("/*") ||
          trimmed.startsWith("<!--")
        ) {
          return;
        }
        const allowed = OLD_BRAND_TECH_ALLOWLIST.some(
          (entry) => entry.file === rel && entry.pattern.test(line),
        );
        if (!allowed) offenders.push(`${rel}:${index + 1}: ${trimmed}`);
      });
    }

    expect(offenders).toEqual([]);
  });

  it("uses Maixu/脉序 in demo mock payloads while keeping the Lance-worker UA", () => {
    const api = read("src/lib/api.ts");
    const mockData = read("src/lib/mock/data.ts");
    const logs = read("src/app/(main)/system/logs/page.tsx");
    const icon = read("src/app/icon.svg");

    // mockReport 标题
    expect(api).toContain("# 脉序 Maixu 渗透测试报告");
    expect(api).not.toContain("# Lance 渗透测试报告");

    // mock prompt 模板
    expect(mockData).not.toContain("你是 Lance 的");
    expect(mockData).toContain("你是「脉序」的规划者");
    expect(mockData).toContain("你是「脉序」的规划者(v2)");
    expect(mockData).toContain("你是「脉序」的「${a.name}」");
    // 技术标识保留
    expect(mockData).toContain("User-Agent: Lance-worker/1.0");

    // 日志 mock 首行
    expect(logs).toContain("Maixu v0.1.0 backend listening on :8787");
    expect(logs).not.toContain("Lance v0.1.0");

    // 图标无障碍标签
    expect(icon).toContain('aria-label="脉序 Maixu"');
    expect(icon).not.toContain('aria-label="lance"');
  });
});