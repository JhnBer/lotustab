import { spawn } from "node:child_process";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { asShotCall, isExportShot, shotById } from "../src/shots/catalog.ts";

const frontendRoot = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const repoRoot = path.resolve(frontendRoot, "..");
const vitePort = 9333;
const themes = ["light", "dark"];
const viewport = { width: 1600, height: 1000 };
const captureScale = 1.2;

function fail(message) {
  console.error(message);
  process.exit(1);
}

function parseArgs(argv) {
  const out = { list: false, live: false, allLocales: false, scenario: null, locale: null, theme: null };
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    if (arg === "--list") {
      out.list = true;
      continue;
    }
    if (arg === "--live") {
      out.live = true;
      continue;
    }
    if (arg === "--all-locales") {
      out.allLocales = true;
      continue;
    }
    let flag = arg;
    let inline = null;
    const eq = arg.indexOf("=");
    if (arg.startsWith("--") && eq !== -1) {
      flag = arg.slice(0, eq);
      inline = arg.slice(eq + 1);
    }
    if (flag === "--scenario" || flag === "--locale" || flag === "--theme") {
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
      out[flag.slice(2)] = items;
      continue;
    }
    fail(`unknown argument ${arg}`);
  }
  return out;
}

function readLocales() {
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

async function loadScenarios() {
  const dir = path.join(frontendRoot, "src/shots/scenarios");
  const files = fs.readdirSync(dir).filter((name) => name.endsWith(".ts")).sort();
  const scenarios = [];
  const seen = new Set();
  for (const file of files) {
    const mod = await import(pathToFileURL(path.join(dir, file)).href);
    const scenario = mod.scenario;
    if (!scenario || typeof scenario.id !== "string" || !Array.isArray(scenario.shots)) {
      fail(`${file} must export a scenario with id and shots`);
    }
    if (seen.has(scenario.id)) {
      fail(`duplicate scenario ${scenario.id}`);
    }
    seen.add(scenario.id);
    scenarios.push({ ...scenario, shots: resolveShots(scenario) });
  }
  if (scenarios.length === 0) {
    fail("no scenario files in frontend/src/shots/scenarios");
  }
  return scenarios;
}

function resolveShots(scenario) {
  const seen = new Set();
  const shots = [];
  for (const entry of scenario.shots) {
    const call = asShotCall(entry);
    if (seen.has(call.id)) {
      fail(`${scenario.id}: duplicate shot ${call.id}`);
    }
    seen.add(call.id);
    const shot = shotById(call.id);
    if (!shot) {
      fail(`${scenario.id}: unknown shot ${call.id}`);
    }
    if ((call.database != null || call.tables != null) && !isExportShot(shot)) {
      fail(`${scenario.id}: ${call.id} does not accept database or tables`);
    }
    if (call.connectionTint != null && typeof call.connectionTint !== "boolean") {
      fail(`${scenario.id}: ${call.id} connectionTint must be true or false`);
    }
    if (call.tables && !call.database) {
      fail(`${scenario.id}: ${call.id} tables need a database`);
    }
    for (const table of call.tables ?? []) {
      if (!/^[^.]+\.[^.]+$/.test(table)) {
        fail(`${scenario.id}: table must be schema.name, got ${table}`);
      }
    }
    shots.push({ call, shot });
  }
  return shots;
}

function describe(shot) {
  if (shot.menu) {
    return `menu /${shot.menu}`;
  }
  if (shot.open && "table" in shot.open) {
    return `table ${shot.open.table}`;
  }
  if (shot.open?.dialog) {
    return `dialog ${shot.open.dialog}`;
  }
  return "shot";
}

function printList(scenarios) {
  for (const scenario of scenarios) {
    console.log(scenario.id);
    for (const { call, shot } of scenario.shots) {
      const extra = [];
      if (call.database) {
        extra.push(`database=${call.database}`);
      }
      if (call.tables) {
        extra.push(`tables=${call.tables.join(",")}`);
      }
      if (call.connectionTint) {
        extra.push("connectionTint");
      }
      const suffix = extra.length > 0 ? ` ${extra.join(" ")}` : "";
      console.log(`  ${call.id}  ${describe(shot)}${suffix}`);
    }
  }
}

function command(cmd, args, cwd) {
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

async function psql(sql) {
  const compose = path.join(repoRoot, ".docker/docker-compose.yaml");
  return (await command(
    "docker",
    ["compose", "-f", compose, "exec", "-T", "postgres", "psql", "-U", "postgres", "-d", "lotustab", "-v", "ON_ERROR_STOP=1", "-t", "-A", "-c", sql],
    repoRoot,
  )).trim();
}

async function refreshFixture() {
  const compose = path.join(repoRoot, ".docker/docker-compose.yaml");
  let running = "";
  try {
    running = await command("docker", ["compose", "-f", compose, "ps", "--status", "running", "--services"], repoRoot);
  } catch (err) {
    fail(`Postgres is not running. Start it with: docker compose -f .docker/docker-compose.yaml up -d\n${err instanceof Error ? err.message : err}`);
  }
  if (!running.split("\n").map((line) => line.trim()).includes("postgres")) {
    fail("Postgres is not running. Start it with: docker compose -f .docker/docker-compose.yaml up -d");
  }
  const tables = JSON.parse(await psql(`
    SELECT COALESCE(json_agg(row_to_json(t) ORDER BY t.name), '[]'::json)
    FROM (
      SELECT n.nspname AS schema, c.relname AS name,
        CASE WHEN c.relkind IN ('v', 'm') THEN 'view' ELSE 'table' END AS type
      FROM pg_class c
      JOIN pg_namespace n ON n.oid = c.relnamespace
      WHERE n.nspname = 'public' AND c.relkind IN ('r', 'v', 'm', 'p')
    ) t
  `));
  const products = JSON.parse(await psql(`
    SELECT COALESCE(json_agg(row_to_json(t) ORDER BY t.id), '[]'::json)
    FROM (
      SELECT id, sku, name, price::float8 AS price, stock, active
      FROM public.products
      ORDER BY id
      LIMIT 100
    ) t
  `));
  const total = Number(await psql("SELECT count(*)::int FROM public.products"));
  if (!Number.isInteger(total)) {
    fail("could not read public.products");
  }
  const fixturePath = path.join(frontendRoot, "src/shots/fixture.json");
  const fixture = JSON.parse(fs.readFileSync(fixturePath, "utf8"));
  fixture.tables.lotustab = tables;
  fixture.products.rows = products.map((row) => [row.id, row.sku, row.name, row.price, row.stock, row.active]);
  fixture.products.total = total;
  fs.writeFileSync(fixturePath, `${JSON.stringify(fixture, null, 2)}\n`);
}

function startVite() {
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

function shotURL(call) {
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
  return `http://127.0.0.1:${vitePort}/?${params.toString()}`;
}

async function capture(page, scenario, call, locale, theme) {
  const dir = path.join(repoRoot, "showcase/screenshots/generated", scenario.id, call.id);
  fs.mkdirSync(dir, { recursive: true });
  const file = path.join(dir, `${locale}-${theme}.webp`);
  await page.addInitScript(({ locale: nextLocale, theme: nextTheme, connectionTint }) => {
    localStorage.setItem("lotustab.locale", nextLocale);
    localStorage.setItem("vueuse-color-scheme", nextTheme);
    if (connectionTint) {
      localStorage.setItem("lotustab.connectionTint", "true");
    }
    document.documentElement.lang = nextLocale;
    document.documentElement.classList.toggle("dark", nextTheme === "dark");
    document.documentElement.style.colorScheme = nextTheme;
  }, { locale, theme, connectionTint: call.connectionTint === true });
  await page.goto(shotURL(call), { waitUntil: "load" });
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
  const client = await page.context().newCDPSession(page);
  try {
    const shot = await client.send("Page.captureScreenshot", {
      format: "webp",
      quality: 90,
      captureBeyondViewport: false,
      clip: {
        x: 0,
        y: 0,
        width: viewport.width,
        height: viewport.height,
        scale: captureScale,
      },
    });
    fs.writeFileSync(file, Buffer.from(shot.data, "base64"));
  } finally {
    await client.detach();
  }
  console.log(path.relative(repoRoot, file));
}

async function main() {
  const args = parseArgs(process.argv.slice(2));
  const locales = readLocales();
  const scenarios = await loadScenarios();
  if (args.list) {
    printList(scenarios);
    return;
  }
  const chosenScenarios = args.scenario
    ? args.scenario.map((id) => {
      const found = scenarios.find((scenario) => scenario.id === id);
      if (!found) {
        fail(`unknown scenario ${id}`);
      }
      return found;
    })
    : scenarios;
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
  if (args.live) {
    await refreshFixture();
  }

  const { chromium } = await import("playwright");
  const vite = startVite();
  let browser;
  try {
    await vite.ready;
    browser = await chromium.launch();
    for (const scenario of chosenScenarios) {
      for (const { call } of scenario.shots) {
        for (const locale of chosenLocales) {
          for (const theme of chosenThemes) {
            const context = await browser.newContext({
              viewport,
              deviceScaleFactor: 1,
              reducedMotion: "reduce",
            });
            const page = await context.newPage();
            try {
              await capture(page, scenario, call, locale, theme);
            } catch (err) {
              const message = err instanceof Error ? err.message : String(err);
              throw new Error(`${scenario.id}/${call.id} ${locale} ${theme}: ${message}`);
            } finally {
              await context.close();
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
