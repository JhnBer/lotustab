// Screen recordings of the Vue UI: one mp4 per video, locale, and theme.
// A video opens a catalog shot, then plays its steps with a visible cursor while Chromium's
// screencast records the page. ffmpeg turns the frames into a constant-rate H.264 mp4.
import { spawn } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { asShotCall, shotById } from "../src/shots/catalog.ts";
import {
  captureScale,
  chooseLocalesAndThemes,
  fail,
  frontendRoot,
  importAll,
  openShot,
  parseArgs,
  repoRoot,
  shotURL,
  startVite,
  viewport,
} from "./shotkit.mjs";

const FPS = 30;
/**
 * The layout is the same 1600×1000 as the screenshots. Screencast frames ignore the emulated
 * device scale, so the browser starts with a real one instead (--force-device-scale-factor):
 * frames come out at 1.2× in device pixels. (CSS zoom would misplace popovers and menus.)
 */
const screen = {
  width: Math.round(viewport.width * captureScale),
  height: Math.round(viewport.height * captureScale),
};
const OUTPUT = path.join(repoRoot, "showcase/videos/generated");
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

// ---- Scenarios

async function loadScenarios() {
  const scenarios = [];
  const seen = new Set();
  for (const { file, value: scenario } of await importAll(path.join(frontendRoot, "src/shots/videos"), "scenario")) {
    if (!scenario || typeof scenario.id !== "string" || !Array.isArray(scenario.videos)) {
      fail(`${file} must export a scenario with id and videos`);
    }
    if (seen.has(scenario.id)) {
      fail(`duplicate video scenario ${scenario.id}`);
    }
    seen.add(scenario.id);
    const ids = new Set();
    for (const video of scenario.videos) {
      if (ids.has(video.id)) {
        fail(`${scenario.id}: duplicate video ${video.id}`);
      }
      ids.add(video.id);
      const start = asShotCall(video.start);
      if (!shotById(start.id)) {
        fail(`${scenario.id}/${video.id}: unknown start shot ${start.id}`);
      }
    }
    scenarios.push(scenario);
  }
  if (scenarios.length === 0) {
    fail("no video files in frontend/src/shots/videos");
  }
  return scenarios;
}

function localeNames() {
  const text = fs.readFileSync(path.join(frontendRoot, "src/i18n.ts"), "utf8");
  const names = {};
  for (const match of text.matchAll(/\{\s*id:\s*"([^"]+)",\s*name:\s*"([^"]+)"\s*\}/g)) {
    names[match[1]] = match[2];
  }
  return names;
}

function translator(locale) {
  const catalog = JSON.parse(fs.readFileSync(path.join(frontendRoot, "src/locales", `${locale}.json`), "utf8"));
  return (key) => {
    const value = key.split(".").reduce((node, part) => (node == null ? node : node[part]), catalog);
    if (typeof value !== "string") {
      throw new Error(`no ${locale} text for ${key}`);
    }
    return value;
  };
}

// ---- Cursor drawn into the page, since screencasts do not show the real one

function installCursor() {
  const arrow =
    "data:image/svg+xml," +
    encodeURIComponent(
      '<svg xmlns="http://www.w3.org/2000/svg" width="28" height="28" viewBox="0 0 28 28">' +
        '<path d="M5 3 L5 22 L10 17.5 L13.5 25 L17 23.5 L13.6 16 L20 16 Z" fill="#111" stroke="#fff" stroke-width="1.6" stroke-linejoin="round"/>' +
        "</svg>",
    );
  const mount = () => {
    const style = document.createElement("style");
    style.textContent = `
      #video-cursor { position: fixed; left: 0; top: 0; width: 28px; height: 28px; margin: -3px 0 0 -5px;
        background: url("${arrow}") no-repeat; background-size: 28px 28px; pointer-events: none; z-index: 2147483647;
        transition: scale 90ms ease-out; filter: drop-shadow(0 1px 2px rgb(0 0 0 / .35)); }
      #video-cursor.down { scale: .86; }
      .video-ripple { position: fixed; width: 34px; height: 34px; margin: -17px 0 0 -17px; border-radius: 50%;
        background: rgb(127 127 127 / .35); pointer-events: none; z-index: 2147483646;
        animation: video-ripple 450ms ease-out forwards; }
      @keyframes video-ripple { from { scale: .3; opacity: 1; } to { scale: 1.4; opacity: 0; } }`;
    document.documentElement.append(style);
    const cursor = document.createElement("div");
    cursor.id = "video-cursor";
    cursor.style.translate = "-100px -100px";
    document.documentElement.append(cursor);
    addEventListener("mousemove", (e) => {
      cursor.style.translate = `${e.clientX}px ${e.clientY}px`;
    }, true);
    addEventListener("mousedown", (e) => {
      cursor.classList.add("down");
      const ripple = document.createElement("div");
      ripple.className = "video-ripple";
      ripple.style.left = `${e.clientX}px`;
      ripple.style.top = `${e.clientY}px`;
      document.documentElement.append(ripple);
      setTimeout(() => ripple.remove(), 500);
    }, true);
    addEventListener("mouseup", () => cursor.classList.remove("down"), true);
  };
  if (document.readyState === "loading") {
    addEventListener("DOMContentLoaded", mount);
  } else {
    mount();
  }
}

// ---- Player

class Player {
  constructor(page, ctx, t) {
    this.page = page;
    this.ctx = ctx;
    this.t = t;
    this.x = viewport.width * 0.62;
    this.y = viewport.height * 0.7;
  }

  value(dynamic) {
    return typeof dynamic === "function" ? dynamic(this.ctx) : dynamic;
  }

  locate(target) {
    const { page, t } = this;
    if (typeof target === "string") {
      return page.locator(target).first();
    }
    const scope = target.in ? page.locator(target.in).last() : page;
    let found;
    if ("role" in target) {
      const name = target.key ? t(target.key) : target.name;
      found = scope.getByRole(target.role, name == null ? {} : { name, exact: target.exact ?? false });
    } else if ("text" in target) {
      found = scope.getByText(t(target.text), { exact: target.exact ?? false });
    } else {
      found = scope.getByText(target.literal, { exact: target.exact ?? false });
    }
    return found.nth(target.nth ?? 0);
  }

  /** Eased move that lasts `ms` however slow each mouse event is to deliver. */
  async moveTo(x, y) {
    const distance = Math.hypot(x - this.x, y - this.y);
    const ms = Math.min(700, Math.max(240, 180 + distance * 0.4));
    const ease = (p) => (p < 0.5 ? 4 * p * p * p : 1 - (-2 * p + 2) ** 3 / 2);
    const from = { x: this.x, y: this.y };
    const started = performance.now();
    for (;;) {
      const p = Math.min(1, (performance.now() - started) / ms);
      const e = ease(p);
      await this.page.mouse.move(from.x + (x - from.x) * e, from.y + (y - from.y) * e);
      if (p >= 1) {
        break;
      }
      await sleep(8);
    }
    this.x = x;
    this.y = y;
  }

  /** Scrolls the element into view smoothly, waits until it stops moving, returns its center. */
  async reach(locator) {
    await locator.waitFor({ state: "visible", timeout: 8000 });
    await locator.evaluate((el) => el.scrollIntoView({ behavior: "smooth", block: "nearest" }));
    let last = null;
    for (let i = 0; i < 60; i += 1) {
      const box = await locator.boundingBox();
      if (box && last && box.x === last.x && box.y === last.y) {
        break;
      }
      last = box;
      await sleep(30);
    }
    if (!last) {
      throw new Error("element has no box");
    }
    return { x: last.x + last.width / 2, y: last.y + last.height / 2 };
  }

  async clickAt(locator, button = "left") {
    let point = await this.reach(locator);
    await this.moveTo(point.x, point.y);
    // The layout can shift while the cursor travels (a list loads, a section opens):
    // follow the element until the cursor is on it, so the click never lands on the overlay.
    for (let i = 0; i < 4; i += 1) {
      point = await this.reach(locator);
      if (Math.hypot(point.x - this.x, point.y - this.y) < 2) {
        break;
      }
      await this.moveTo(point.x, point.y);
    }
    await sleep(80);
    await this.page.mouse.down({ button });
    await sleep(60);
    await this.page.mouse.up({ button });
    await sleep(180);
  }

  async option(choice) {
    const list = this.page.locator('[role="listbox"]').last();
    await list.waitFor({ state: "visible", timeout: 5000 });
    await sleep(250);
    const options = list.getByRole("option");
    if (typeof choice === "number") {
      return options.nth(choice);
    }
    const name = typeof choice === "string" ? choice : this.t(choice.key);
    return options.filter({ hasText: name }).first();
  }

  async run(step) {
    if ("wait" in step) {
      await sleep(step.wait);
    } else if ("click" in step) {
      await this.clickAt(this.locate(step.click), step.right ? "right" : "left");
    } else if ("hover" in step) {
      const point = await this.reach(this.locate(step.hover));
      await this.moveTo(point.x, point.y);
    } else if ("type" in step) {
      await this.clickAt(this.locate(step.type));
      if (step.replace) {
        await this.page.keyboard.press("ControlOrMeta+A");
        await sleep(120);
      }
      // Each key already takes a round trip to the browser; the delay comes on top.
      await this.page.keyboard.type(this.value(step.text), { delay: 12 });
      await sleep(150);
    } else if ("pick" in step) {
      await this.clickAt(this.locate(step.pick));
      const option = await this.option(this.value(step.option));
      await this.clickAt(option);
    } else if ("waitFor" in step) {
      await this.locate(step.waitFor).waitFor({ state: "visible", timeout: step.timeout ?? 8000 });
    } else {
      throw new Error(`unknown step ${JSON.stringify(step)}`);
    }
  }
}

// ---- Recording

/** Saves every screencast frame with its time; Chromium only sends a frame when the page changes. */
async function startRecording(page, dir) {
  const client = await page.context().newCDPSession(page);
  const frames = [];
  client.on("Page.screencastFrame", ({ data, metadata, sessionId }) => {
    const file = path.join(dir, `f${String(frames.length).padStart(6, "0")}.png`);
    fs.writeFileSync(file, Buffer.from(data, "base64"));
    frames.push({ file, time: metadata.timestamp });
    client.send("Page.screencastFrameAck", { sessionId }).catch(() => {});
  });
  await client.send("Page.startScreencast", {
    format: "png",
    // No size limit: a limit of 1920 would shrink the 1921-px frame below the picture size.
    everyNthFrame: 1,
  });
  return async () => {
    const end = Date.now() / 1000;
    await client.send("Page.stopScreencast");
    await client.detach();
    return { frames, end };
  };
}

function encode({ frames, end }, dir, out) {
  if (frames.length === 0) {
    throw new Error("no frames recorded");
  }
  const lines = ["ffconcat version 1.0"];
  frames.forEach((frame, i) => {
    const next = i + 1 < frames.length ? frames[i + 1].time : end;
    lines.push(`file '${frame.file}'`, `duration ${Math.max(0.001, next - frame.time).toFixed(4)}`);
  });
  // The concat demuxer ignores the last duration unless the file is listed again.
  lines.push(`file '${frames[frames.length - 1].file}'`);
  const list = path.join(dir, "frames.txt");
  fs.writeFileSync(list, `${lines.join("\n")}\n`);
  return new Promise((resolve, reject) => {
    const ffmpeg = spawn("ffmpeg", [
      "-y", "-loglevel", "error",
      "-f", "concat", "-safe", "0", "-i", list,
      // The scaled window can come out a pixel larger than 1920×1200.
      "-vf", `fps=${FPS},crop=${screen.width}:${screen.height}:0:0,format=yuv420p`,
      "-c:v", "libx264", "-crf", "18", "-preset", "slow", "-movflags", "+faststart",
      out,
    ], { stdio: ["ignore", "ignore", "pipe"] });
    let log = "";
    ffmpeg.stderr.on("data", (chunk) => {
      log += chunk;
    });
    ffmpeg.on("error", (err) => reject(err.code === "ENOENT" ? new Error("ffmpeg is not installed (brew install ffmpeg)") : err));
    ffmpeg.on("close", (code) => (code === 0 ? resolve() : reject(new Error(log.trim() || `ffmpeg exited ${code}`))));
  });
}

async function record(browser, scenario, video, locale, theme, names) {
  const start = asShotCall(video.start);
  const context = await browser.newContext({
    // The window size from launch() is the viewport; an emulated one would drop the device scale.
    viewport: null,
    reducedMotion: "no-preference",
  });
  const tmp = fs.mkdtempSync(path.join(os.tmpdir(), "lotustab-video-"));
  try {
    const page = await context.newPage();
    await page.addInitScript(installCursor);
    await openShot(page, shotURL(start, { video: "1" }), { locale, theme, connectionTint: start.connectionTint });
    const ctx = { locale, theme, localeName: (id) => names[id] ?? id };
    const player = new Player(page, ctx, translator(locale));
    await page.mouse.move(player.x, player.y);
    await sleep(300);
    const stop = await startRecording(page, tmp);
    for (const [i, step] of video.steps.entries()) {
      try {
        await player.run(step);
      } catch (err) {
        const message = err instanceof Error ? err.message.split("\n")[0] : String(err);
        const picture = path.join(os.tmpdir(), `lotustab-video-failed-${scenario.id}-${video.id}.png`);
        await page.screenshot({ path: picture }).catch(() => {});
        throw new Error(`step ${i + 1} ${JSON.stringify(step)}: ${message}\nscreen at failure: ${picture}`);
      }
    }
    const recording = await stop();
    const dir = path.join(OUTPUT, scenario.id, video.id);
    fs.mkdirSync(dir, { recursive: true });
    const out = path.join(dir, `${locale}-${theme}.mp4`);
    await encode(recording, tmp, out);
    console.log(path.relative(repoRoot, out));
  } finally {
    await context.close();
    fs.rmSync(tmp, { recursive: true, force: true });
  }
}

// ---- CLI

function printList(scenarios) {
  for (const scenario of scenarios) {
    console.log(scenario.id);
    for (const video of scenario.videos) {
      console.log(`  ${video.id}  from ${asShotCall(video.start).id}, ${video.steps.length} steps`);
    }
  }
}

async function main() {
  const args = parseArgs(process.argv.slice(2), {
    booleanFlags: ["--list", "--all-locales"],
    valueFlags: ["--scenario", "--video", "--locale", "--theme"],
  });
  const scenarios = await loadScenarios();
  if (args.list) {
    printList(scenarios);
    return;
  }
  const chosenScenarios = args.scenario
    ? args.scenario.map((id) => scenarios.find((scenario) => scenario.id === id) ?? fail(`unknown scenario ${id}`))
    : scenarios;
  const jobs = [];
  for (const scenario of chosenScenarios) {
    for (const video of scenario.videos) {
      if (!args.video || args.video.includes(video.id)) {
        jobs.push({ scenario, video });
      }
    }
  }
  for (const id of args.video ?? []) {
    if (!jobs.some((job) => job.video.id === id)) {
      fail(`unknown video ${id}`);
    }
  }
  const { locales, themes } = chooseLocalesAndThemes(args);
  const names = localeNames();

  const { chromium } = await import("playwright");
  const vite = startVite();
  let browser;
  try {
    await vite.ready;
    browser = await chromium.launch({
      args: [
        `--force-device-scale-factor=${captureScale}`,
        `--window-size=${viewport.width},${viewport.height}`,
      ],
    });
    for (const { scenario, video } of jobs) {
      for (const locale of locales) {
        for (const theme of themes) {
          // One retry: a long run should not stop on a single timing hiccup.
          for (let attempt = 1; ; attempt += 1) {
            try {
              await record(browser, scenario, video, locale, theme, names);
              break;
            } catch (err) {
              const message = `${scenario.id}/${video.id} ${locale} ${theme}: ${err instanceof Error ? err.message : String(err)}`;
              if (attempt >= 2) {
                throw new Error(message);
              }
              console.warn(`${message}\nretrying`);
            }
          }
        }
      }
    }
  } finally {
    await browser?.close();
    vite.child.kill("SIGTERM");
  }
}

main().catch((err) => {
  fail(err instanceof Error ? err.message : String(err));
});
