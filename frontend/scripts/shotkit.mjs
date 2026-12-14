// Shared by shots.mjs (pictures) and videos.mjs (screen recordings).
import { spawn } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

export const frontendRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
export const repoRoot = path.resolve(frontendRoot, "..");
export const vitePort = 9333;
export const themes = ["light", "dark"];
export const viewport = { width: 1600, height: 1000 };
/** 1600×1000 CSS pixels become 1920×1200 pictures. */
export const captureScale = 1.2;

export function fail(message) {
  console.error(message);
  process.exit(1);
}

/**
 * Flags without a value are booleans; `valueFlags` take a comma-separated list.
 * Returns { flagName: true | string[] }, with names in camelCase (--all-locales → allLocales).
 */
export function parseArgs(argv, { booleanFlags, valueFlags }) {
  const out = {};
  const camel = (flag) => flag.slice(2).replace(/-(\w)/g, (_, c) => c.toUpperCase());
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (booleanFlags.includes(arg)) {
      out[camel(arg)] = true;
      continue;
    }
    let flag = arg;
    let inline = null;
    const eq = arg.indexOf("=");
    if (arg.startsWith("--") && eq !== -1) {
      flag = arg.slice(0, eq);
      inline = arg.slice(eq + 1);
    }
    if (valueFlags.includes(flag)) {
      const value = inline ?? argv[i + 1];
      if (inline == null) {
        i += 1;
      }
      if (value == null || value.startsWith("--") || value.trim() === "") {
        fail(`${flag} needs a value`);
      }
      const items = value.split(",").map((item) => item.trim()).filter((item) => item.length > 0);
      if (items.length === 0) {
        fail(`${flag} needs a value`);
      }
      out[camel(flag)] = items;
      continue;
    }
    fail(`unknown argument ${arg}`);
  }
  return out;
}

export function readLocales() {
  const text = fs.readFileSync(path.join(frontendRoot, "src/i18n.ts"), "utf8");
  const block = text.match(/export const LOCALE_OPTIONS = \[([\s\S]*?)\] as const/);
  if (!block) {
    fail("LOCALE_OPTIONS not found in frontend/src/i18n.ts");
  }
  const ids = [...block[1].matchAll(/id:\s*"([^"]+)"/g)].map((match) => match[1]);
  if (ids.length === 0) {
    fail("LOCALE_OPTIONS has no locales");
  }
  for (const id of ids) {
    const file = path.join(frontendRoot, "src/locales", `${id}.json`);
    if (!fs.existsSync(file)) {
      fail(`locale ${id} has no catalog file`);
    }
  }
  return ids;
}

/** Checks --locale / --all-locales / --theme against what exists. */
export function chooseLocalesAndThemes(args) {
  const locales = readLocales();
  if (args.allLocales && args.locale) {
    fail("--all-locales cannot be combined with --locale");
  }
  const chosenLocales = args.locale ?? locales;
  for (const locale of chosenLocales) {
    if (!locales.includes(locale)) {
      fail(`unknown locale ${locale}`);
    }
  }
  if (args.allLocales) {
    console.log(`locales: ${chosenLocales.join(", ")}`);
  }
  const chosenThemes = args.theme ?? themes;
  for (const theme of chosenThemes) {
    if (!themes.includes(theme)) {
      fail(`unknown theme ${theme}`);
    }
  }
  return { locales: chosenLocales, themes: chosenThemes };
}

/** Imports every .ts file in a folder and returns its `exportName`, sorted by file name. */
export async function importAll(dir, exportName) {
  const files = fs.readdirSync(dir).filter((name) => name.endsWith(".ts")).sort();
  const out = [];
  for (const file of files) {
    const mod = await import(pathToFileURL(path.join(dir, file)).href);
    out.push({ file, value: mod[exportName] });
  }
  return out;
}

export function command(cmd, args, cwd) {
  return new Promise((resolve, reject) => {
    const child = spawn(cmd, args, { cwd, stdio: ["ignore", "pipe", "pipe"] });
    let stdout = "";
    let stderr = "";
    child.stdout.on("data", (chunk) => {
      stdout += chunk;
    });
    child.stderr.on("data", (chunk) => {
      stderr += chunk;
    });
    child.on("error", reject);
    child.on("close", (code) => {
      if (code !== 0) {
        reject(new Error(stderr.trim() || stdout.trim() || `${cmd} exited ${code}`));
        return;
      }
      resolve(stdout);
    });
  });
}

export function startVite() {
  const child = spawn(
    process.platform === "win32" ? "npx.cmd" : "npx",
    ["vite", "--host", "127.0.0.1", "--port", String(vitePort), "--strictPort"],
    {
      cwd: frontendRoot,
      env: { ...process.env, VITE_SHOTS: "1", WAILS_VITE_PORT: String(vitePort) },
      stdio: ["ignore", "pipe", "pipe"],
    },
  );
  let log = "";
  const ready = new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error(`vite did not start\n${log}`)), 30000);
    const onData = (chunk) => {
      log += chunk;
      if (log.includes(`http://127.0.0.1:${vitePort}`)) {
        clearTimeout(timer);
        resolve();
      }
    };
    child.stdout.on("data", onData);
    child.stderr.on("data", onData);
    child.on("exit", (code) => {
      clearTimeout(timer);
      reject(new Error(`vite exited ${code}\n${log}`));
    });
  });
  return { child, ready };
}

/** URL of a catalog shot; `extra` adds query parameters (videos pass video=1). */
export function shotURL(call, extra = {}) {
  const params = new URLSearchParams({ shot: call.id });
  if (call.database) {
    params.set("database", call.database);
  }
  if (call.tables) {
    params.set("tables", call.tables.join(","));
  }
  if (call.connectionTint) {
    params.set("connectionTint", "1");
  }
  for (const [key, value] of Object.entries(extra)) {
    params.set(key, value);
  }
  return `http://127.0.0.1:${vitePort}/?${params.toString()}`;
}

/** Opens a shot in the given language and theme and waits until the director and web fonts are done. */
export async function openShot(page, url, { locale, theme, connectionTint }) {
  await page.addInitScript(({ locale: nextLocale, theme: nextTheme, connectionTint: tint }) => {
    localStorage.setItem("lotustab.locale", nextLocale);
    localStorage.setItem("vueuse-color-scheme", nextTheme);
    if (tint) {
      localStorage.setItem("lotustab.connectionTint", "true");
    }
    document.documentElement.lang = nextLocale;
    document.documentElement.classList.toggle("dark", nextTheme === "dark");
    document.documentElement.style.colorScheme = nextTheme;
  }, { locale, theme, connectionTint: connectionTint === true });
  await page.goto(url, { waitUntil: "load" });
  await page.waitForFunction(() => {
    const root = document.documentElement;
    return root.dataset.shotReady === "1" || typeof root.dataset.shotError === "string";
  }, null, { timeout: 20000 });
  const shotError = await page.evaluate(() => document.documentElement.dataset.shotError || "");
  if (shotError) {
    throw new Error(shotError);
  }
  const fonts = await page.evaluate(async (nextLocale) => {
    async function familyLoaded(family) {
      for (let attempt = 0; attempt < 20; attempt += 1) {
        await document.fonts.ready;
        let loaded = false;
        document.fonts.forEach((face) => {
          if (face.family.replaceAll('"', "") === family && face.status === "loaded") {
            loaded = true;
          }
        });
        if (loaded) {
          return true;
        }
        await new Promise((resolve) => setTimeout(resolve, 100));
      }
      return false;
    }
    return {
      inter: await familyLoaded("Inter"),
      zen: nextLocale !== "ja" || await familyLoaded("Zen Kaku Gothic New"),
    };
  }, locale);
  if (!fonts.inter || !fonts.zen) {
    throw new Error(`web font did not load (Inter ${fonts.inter}, Zen Kaku Gothic New ${fonts.zen})`);
  }
}
