/**
 * Renders the deck. Runs the Vite dev server in-process and drives Chrome.
 *
 *   tsx scripts/render.ts png    [--figs=a,b] [--scale=1.5]
 *   tsx scripts/render.ts pdf
 *   tsx scripts/render.ts video  --figs=a [--fps=30] [--format=mp4,webm,gif]
 *   tsx scripts/render.ts html
 *   tsx scripts/render.ts lint
 */
import { spawn } from "node:child_process";
import { existsSync, mkdirSync, readFileSync, renameSync, rmSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { chromium, type Browser, type Page } from "playwright-core";
import { build, createServer, type ViteDevServer } from "vite";
import { parse as parseYaml } from "yaml";
import { SLIDES, pageLabel } from "@explainer/figures";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const DECK = path.join(ROOT, "apps", "deck");
const OUT = path.join(ROOT, "out");
const SLIDE_DIR = path.join(OUT, "slides");

type Args = Record<string, string>;

function parseArgs(argv: string[]): { cmd: string; args: Args } {
  const [cmd = "png", ...rest] = argv;
  const args: Args = {};
  for (const a of rest) {
    const m = /^--([^=]+)(?:=(.*))?$/.exec(a);
    if (m) args[m[1] as string] = m[2] ?? "1";
  }
  return { cmd, args };
}

function selected(args: Args) {
  const want = args.figs?.split(",").filter(Boolean);
  return SLIDES.map((fig, index) => ({ fig, index })).filter(
    ({ fig }) => !want || want.includes(fig.id),
  );
}

async function openBrowser(): Promise<Browser> {
  try {
    return await chromium.launch({ channel: "chrome", headless: true });
  } catch {
    return await chromium.launch({ headless: true });
  }
}

async function withDeck<T>(fn: (url: string, browser: Browser) => Promise<T>): Promise<T> {
  const server: ViteDevServer = await createServer({
    root: DECK,
    configFile: path.join(DECK, "vite.config.ts"),
    logLevel: "error",
    server: { port: 0, host: "127.0.0.1" },
  });
  await server.listen();
  const url = server.resolvedUrls?.local[0];
  if (!url) throw new Error("vite did not report a URL");
  const browser = await openBrowser();
  try {
    return await fn(url.replace(/\/$/, ""), browser);
  } finally {
    await browser.close();
    await server.close();
  }
}

async function openStill(browser: Browser, url: string, id: string, scale: number): Promise<Page> {
  const ctx = await browser.newContext({
    viewport: { width: 1920, height: 1080 },
    deviceScaleFactor: scale,
  });
  const page = await ctx.newPage();
  page.on("pageerror", (e) => console.error("[page error]", e.message));
  page.on("console", (m) => {
    if (m.type() === "error") console.error("[console]", m.text());
  });
  await page.goto(`${url}/?mode=still&id=${id}&t=0`);
  await page.waitForFunction(() => window.__ready === true, null, { timeout: 30_000 });
  return page;
}

async function setT(page: Page, t: number): Promise<void> {
  await page.evaluate((v) => window.__setT?.(v), t);
  await page.evaluate(() => new Promise<void>((r) => requestAnimationFrame(() => r())));
}

const slideBox = { x: 0, y: 0, width: 1920, height: 1080 };

const pad = (n: number) => String(n + 1).padStart(2, "0");

async function png(args: Args): Promise<void> {
  const scale = Number(args.scale ?? 1.5);
  mkdirSync(path.join(SLIDE_DIR, "steps"), { recursive: true });
  const manifest: ({ id: string; index: number } & Record<string, unknown>)[] = [];
  await withDeck(async (url, browser) => {
    for (const { fig, index } of selected(args)) {
      const page = await openStill(browser, url, fig.id, scale);
      const stepFiles: string[] = [];
      for (let k = 0; k < fig.steps.length; k++) {
        const step = fig.steps[k];
        if (!step) continue;
        await setT(page, step.to);
        const file = path.join(SLIDE_DIR, "steps", `${pad(index)}-${fig.id}-s${k + 1}.png`);
        await page.screenshot({ path: file, clip: slideBox });
        stepFiles.push(path.relative(OUT, file));
      }
      await setT(page, fig.duration);
      const finalFile = path.join(SLIDE_DIR, `${pad(index)}-${fig.id}.png`);
      await page.screenshot({ path: finalFile, clip: slideBox });
      await page.context().close();
      console.log(`png  ${fig.id}  (${fig.steps.length} steps)`);
      manifest.push({
        id: fig.id,
        index,
        page: pageLabel(index),
        eyebrow: fig.eyebrow,
        title: fig.title,
        caption: fig.caption,
        notes: fig.notes,
        theme: fig.theme,
        bare: fig.bare ?? false,
        duration: fig.duration,
        facts: fig.facts,
        image: path.relative(OUT, finalFile),
        steps: fig.steps.map((s, k) => ({ id: s.id, label: s.label, image: stepFiles[k] })),
      });
    }
  });
  const file = path.join(SLIDE_DIR, "manifest.json");
  let existing: { id: string; index: number }[] = [];
  if (args.figs && existsSync(file)) {
    const prior = JSON.parse(readFileSync(file, "utf8")) as { slides: { id: string; index: number }[] };
    const ids = new Set(manifest.map((m) => m.id));
    existing = prior.slides.filter((m) => !ids.has(m.id));
  }
  const all = [...existing, ...manifest].sort((a, b) => a.index - b.index);
  writeFileSync(file, JSON.stringify({ generated: new Date().toISOString(), slides: all }, null, 2));
}

async function pdf(): Promise<void> {
  mkdirSync(OUT, { recursive: true });
  const file = path.join(OUT, "kodama-how-it-works.pdf");
  await withDeck(async (url, browser) => {
    const ctx = await browser.newContext({ viewport: { width: 1920, height: 1080 } });
    const page = await ctx.newPage();
    await page.goto(`${url}/?mode=print`);
    await page.waitForFunction(() => window.__ready === true, null, { timeout: 30_000 });
    // The page size comes from `@page { size: 1920px 1080px }` in deck.css, so
    // one slide is exactly one page (20 x 11.25 in, vector, 16:9).
    await page.pdf({
      path: file,
      preferCSSPageSize: true,
      printBackground: true,
      margin: { top: "0", right: "0", bottom: "0", left: "0" },
    });
  });
  console.log(`pdf  ${path.relative(ROOT, file)}`);
}

function run(cmd: string, argv: string[]): Promise<void> {
  return new Promise((resolve, reject) => {
    const p = spawn(cmd, argv, { stdio: ["ignore", "ignore", "inherit"] });
    p.on("error", reject);
    p.on("exit", (code) => (code === 0 ? resolve() : reject(new Error(`${cmd} exited ${code}`))));
  });
}

async function video(args: Args): Promise<void> {
  const fps = Number(args.fps ?? 30);
  const formats = (args.format ?? "mp4").split(",");
  const hold = Number(args.hold ?? 1.2);
  const dir = path.join(OUT, "clips");
  mkdirSync(dir, { recursive: true });
  await withDeck(async (url, browser) => {
    for (const { fig } of selected(args)) {
      const frames = path.join(OUT, ".frames", fig.id);
      rmSync(frames, { recursive: true, force: true });
      mkdirSync(frames, { recursive: true });
      const page = await openStill(browser, url, fig.id, 1);
      const n = Math.ceil((fig.duration + hold) * fps);
      for (let i = 0; i < n; i++) {
        await setT(page, Math.min(fig.duration, i / fps));
        await page.screenshot({
          path: path.join(frames, `f${String(i).padStart(5, "0")}.png`),
          clip: slideBox,
        });
      }
      await page.context().close();
      const input = ["-y", "-loglevel", "error", "-framerate", String(fps), "-i", path.join(frames, "f%05d.png")];
      if (formats.includes("mp4")) {
        await run("ffmpeg", [
          ...input,
          "-c:v", "libx264", "-pix_fmt", "yuv420p", "-crf", "16", "-movflags", "+faststart",
          path.join(dir, `${fig.id}.mp4`),
        ]);
      }
      if (formats.includes("webm")) {
        await run("ffmpeg", [
          ...input,
          "-c:v", "libvpx-vp9", "-b:v", "0", "-crf", "30", "-pix_fmt", "yuv420p",
          path.join(dir, `${fig.id}.webm`),
        ]);
      }
      if (formats.includes("gif")) {
        await run("ffmpeg", [
          ...input,
          "-vf", "fps=15,scale=960:-1:flags=lanczos,split[s0][s1];[s0]palettegen=max_colors=96[p];[s1][p]paletteuse=dither=bayer:bayer_scale=4",
          path.join(dir, `${fig.id}.gif`),
        ]);
      }
      rmSync(frames, { recursive: true, force: true });
      console.log(`video ${fig.id}  ${n} frames @ ${fps} fps -> ${formats.join(",")}`);
    }
  });
}

async function html(): Promise<void> {
  const outDir = path.join(OUT, ".html-build");
  process.env.SINGLE = "1";
  process.env.OUT_DIR = outDir;
  await build({
    root: DECK,
    configFile: path.join(DECK, "vite.config.ts"),
    logLevel: "warn",
    build: { outDir, emptyOutDir: true },
  });
  mkdirSync(OUT, { recursive: true });
  const target = path.join(OUT, "kodama-how-it-works.html");
  renameSync(path.join(outDir, "index.html"), target);
  rmSync(outDir, { recursive: true, force: true });
  console.log(`html ${path.relative(ROOT, target)}`);
}

interface Facts {
  facts: Record<string, unknown>;
}

async function lint(): Promise<void> {
  const factsFile = path.join(ROOT, "data", "facts.yaml");
  const known = existsSync(factsFile)
    ? Object.keys((parseYaml(readFileSync(factsFile, "utf8")) as Facts).facts ?? {})
    : [];
  let errors = 0;
  let warnings = 0;
  const err = (m: string) => {
    errors++;
    console.error(`  error  ${m}`);
  };
  const warn = (m: string) => {
    warnings++;
    console.warn(`  warn   ${m}`);
  };

  for (const fig of SLIDES) {
    const words = fig.caption.trim() ? fig.caption.trim().split(/\s+/).length : 0;
    if (words > 25) err(`${fig.id}: caption has ${words} words (max 25)`);
    if (fig.steps.length > 5) err(`${fig.id}: ${fig.steps.length} steps (max 5)`);
    if (!fig.bare && fig.title.length > 105) warn(`${fig.id}: title is ${fig.title.length} chars; keep it to one or two lines`);
    const last = fig.steps[fig.steps.length - 1];
    if (!last || Math.abs(last.to - fig.duration) > 1e-6) err(`${fig.id}: last step must end at duration`);
    for (const f of fig.facts) if (!known.includes(f)) err(`${fig.id}: unknown fact id "${f}"`);
  }

  await withDeck(async (url, browser) => {
    for (const fig of SLIDES) {
      const page = await openStill(browser, url, fig.id, 1);
      await setT(page, fig.duration);
      const texts: string[] = await page.evaluate(() =>
        Array.from(document.querySelectorAll(".slide svg text")).map((el) =>
          (el.textContent ?? "").trim(),
        ),
      );
      for (const t of texts) {
        const w = t.split(/\s+/).filter((x) => /[\p{L}\p{N}]/u.test(x)).length;
        if (w > 18) err(`${fig.id}: text block of ${w} words: "${t.slice(0, 60)}..."`);
        else if (w > 12) warn(`${fig.id}: text block of ${w} words: "${t.slice(0, 60)}..."`);
      }
      const bad: string[] = await page.evaluate(() => {
        const out: string[] = [];
        const root = document.querySelector(".slide");
        if (!root) return out;
        const box = root.getBoundingClientRect();
        for (const el of Array.from(root.querySelectorAll("svg text"))) {
          const r = el.getBoundingClientRect();
          if (r.width === 0) continue;
          if (r.left < box.left - 2 || r.right > box.right + 2 || r.top < box.top - 2 || r.bottom > box.bottom + 2) {
            out.push((el.textContent ?? "").trim().slice(0, 40));
          }
        }
        return out;
      });
      for (const b of bad) err(`${fig.id}: text outside the slide: "${b}"`);
      // HTML blocks are marked data-fit; their text must not spill. One-line elements
      // (data-fit="line": title, footer note) are checked for width only, since display
      // glyphs overhang a tight line box without spilling.
      const spilled: string[] = await page.evaluate(() =>
        Array.from(document.querySelectorAll<HTMLElement>(".slide [data-fit]"))
          .filter(
            (el) =>
              el.scrollWidth > el.clientWidth + 1 ||
              (el.dataset.fit !== "line" && el.scrollHeight > el.clientHeight + 1),
          )
          .map((el) => (el.textContent ?? "").trim().slice(0, 50)),
      );
      for (const s of spilled) err(`${fig.id}: text overflows its box: "${s}"`);
      await page.context().close();
    }
  });

  console.log(`lint: ${errors} error(s), ${warnings} warning(s)`);
  if (errors > 0) process.exit(1);
}

const { cmd, args } = parseArgs(process.argv.slice(2));
const commands: Record<string, (a: Args) => Promise<void>> = { png, pdf, video, html, lint };
const fn = commands[cmd];
if (!fn) {
  console.error(`unknown command: ${cmd}`);
  process.exit(2);
}
fn(args).catch((e) => {
  console.error(e);
  process.exit(1);
});
