import fs from "node:fs";
import path from "node:path";
import { asShotCall, isExportShot, shotById } from "../src/shots/catalog.ts";
import {
  captureScale,
  chooseLocalesAndThemes,
  command,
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

async function loadScenarios() {
  const dir = path.join(frontendRoot, "src/shots/scenarios");
  const scenarios = [];
  const seen = new Set();
  for (const { file, value: scenario } of await importAll(dir, "scenario")) {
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

async function capture(page, scenario, call, locale, theme) {
  const dir = path.join(repoRoot, "showcase/screenshots/generated", scenario.id, call.id);
  fs.mkdirSync(dir, { recursive: true });
  const file = path.join(dir, `${locale}-${theme}.webp`);
  await openShot(page, shotURL(call), { locale, theme, connectionTint: call.connectionTint });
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
  const args = parseArgs(process.argv.slice(2), {
    booleanFlags: ["--list", "--live", "--all-locales"],
    valueFlags: ["--scenario", "--locale", "--theme"],
  });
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
  const { locales: chosenLocales, themes: chosenThemes } = chooseLocalesAndThemes(args);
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
