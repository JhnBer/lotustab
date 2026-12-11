import { CancellablePromise } from "@wailsio/runtime";
import { nextTick } from "vue";
import { useExportData } from "@/composables/useExportData";
import { useImportData } from "@/composables/useImportData";
import { useConnectionsStore } from "@/stores/connections";
import { useExplorerStore } from "@/stores/explorer";
import { isTableTab, useQueryStore } from "@/stores/query";
import { useSettingsStore } from "@/stores/settings";
import { guardHostKey, type HostKeyIssue } from "@/lib/hostKey";
import type { Profile } from "@/lib/wails";
import { router } from "@/router";
import {
  connectionOpenerReady,
  openConnectionEdit,
} from "@/shots/connectionEdit";
import { isExportShot, menuPath, shotById, type ImportShotState } from "@/shots/catalog";
import { armExportShot, EXPORT_OUTPUT_DIR } from "@/shots/exportShot";
import { applyImportShot } from "@/shots/importShot";
import { DEMO_DATABASE, MYSQL_PROFILE_ID, PROFILE_ID } from "@/shots/fixture";

function shotParams(): URLSearchParams {
  return new URLSearchParams(window.location.search);
}

function fail(message: string): never {
  throw new Error(message);
}

async function waitUntil(ready: () => boolean, message: string) {
  const start = performance.now();
  while (!ready()) {
    if (performance.now() - start > 4000) {
      fail(message);
    }
    await new Promise((resolve) => setTimeout(resolve, 16));
  }
}

async function waitForDialog(count = 1) {
  await waitUntil(() => document.querySelectorAll('[role="dialog"]').length >= count, "dialog did not open");
}

function qualifiedTable(value: string): { schema: string; name: string } {
  const dot = value.indexOf(".");
  if (dot <= 0 || dot === value.length - 1 || value.indexOf(".", dot + 1) !== -1) {
    fail(`table must be schema.name, got ${value}`);
  }
  return { schema: value.slice(0, dot), name: value.slice(dot + 1) };
}

function tableList(raw: string | null): string[] | undefined {
  if (raw == null) {
    return undefined;
  }
  const tables = raw.split(",").map((item) => item.trim()).filter((item) => item.length > 0);
  if (tables.length === 0) {
    fail("export tables is empty");
  }
  for (const table of tables) {
    qualifiedTable(table);
  }
  return tables;
}

async function openTableShot(qualified: string) {
  const { schema, name } = qualifiedTable(qualified);
  const connections = useConnectionsStore();
  const explorer = useExplorerStore();
  const queries = useQueryStore();
  connections.select(PROFILE_ID);
  await router.replace("/query");
  await nextTick();
  if (!explorer.databases.length) {
    await explorer.loadDatabases(PROFILE_ID);
  }
  if (!explorer.expanded[DEMO_DATABASE]) {
    await explorer.toggleDatabase(PROFILE_ID, DEMO_DATABASE);
  } else if (!explorer.tablesByDb[DEMO_DATABASE]) {
    await explorer.loadTables(PROFILE_ID, DEMO_DATABASE);
  }
  queries.openTable({
    profileId: PROFILE_ID,
    database: DEMO_DATABASE,
    schema,
    name,
  });
  await waitUntil(() => {
    const tab = queries.tabs.find(
      (item) =>
        isTableTab(item) &&
        item.profileId === PROFILE_ID &&
        item.schema === schema &&
        item.name === name &&
        item.view === "data",
    );
    if (tab?.error) {
      fail(tab.error);
    }
    return Boolean(tab && !tab.running && tab.result);
  }, `table ${qualified} did not load`);
}

async function openExportShot(database: string, tables: string[] | undefined) {
  const fileStem = database || "export";
  const done = armExportShot({
    tables,
    outputDir: EXPORT_OUTPUT_DIR,
    fileName: `${fileStem}.sql`,
  });
  useExportData().openExportData(PROFILE_ID, database);
  await done;
  await waitForDialog();
}

async function openImportShot(state: ImportShotState) {
  useImportData().openImportData(MYSQL_PROFILE_ID, "shop");
  await waitForDialog();
  await applyImportShot(state, "shop", waitUntil);
}

async function openConnectionShot(overrides: Profile["params"] = {}) {
  const connections = useConnectionsStore();
  const profile = connections.profileById(PROFILE_ID);
  if (!profile) {
    fail("shot profile is missing");
  }
  await router.replace("/connections");
  await waitUntil(connectionOpenerReady, "connection dialog is not mounted");
  openConnectionEdit({ ...profile, params: { ...profile.params, ...overrides } });
  await waitForDialog();
}

/** Made-up server and fingerprints: these pictures are published. */
const CHANGED_HOST_KEY: HostKeyIssue = {
  code: "ssh_host_key_mismatch",
  address: "bastion.example.com:22",
  via: "",
  keyType: "ssh-ed25519",
  fingerprint: "SHA256:Qm9xV3rT7kLpN2sYd8HfJc4ZaWuE1oGiB6vXnR5tMyA",
  knownFingerprints: ["SHA256:h4Kd9PzLw2RbT6mYqN8sVfC3jXeA7uGoI1nZ5cBvDxE"],
};

/** The warning over the connection form, as after pressing Test. */
async function openHostKeyShot() {
  await openConnectionShot({
    sshEnabled: "true",
    sshHost: "bastion.example.com",
    sshPort: "22",
    sshUser: "deploy",
    sshAuth: "password",
  });
  const failing = () =>
    new CancellablePromise<void>((_, reject) => {
      reject(Object.assign(new Error("SSH host key mismatch"), { cause: CHANGED_HOST_KEY }));
    });
  // Stays pending while the dialog waits for an answer.
  void guardHostKey(failing, { retry: false })().catch(() => {});
  await waitForDialog(2);
}

async function openShot() {
  const params = shotParams();
  const id = params.get("shot") ?? "";
  const shot = shotById(id);
  if (!shot) {
    fail(`unknown shot ${id || "(missing)"}`);
  }
  const database = params.get("database");
  const tables = tableList(params.get("tables"));
  if ((database != null || tables != null) && !isExportShot(shot)) {
    fail(`${shot.id} does not accept database or tables`);
  }
  if (params.get("connectionTint") === "1") {
    useSettingsStore().setConnectionTint(true);
    useConnectionsStore().select(PROFILE_ID);
  }
  if (shot.menu) {
    await router.replace(menuPath(shot.menu));
    await nextTick();
    return;
  }
  if (shot.open && "table" in shot.open) {
    await openTableShot(shot.open.table);
    return;
  }
  if (shot.open?.dialog === "export-data") {
    await openExportShot(database ?? "", tables);
    return;
  }
  if (shot.open?.dialog === "import-data") {
    await openImportShot(shot.open.state);
    return;
  }
  if (shot.open?.dialog === "connection-edit") {
    await openConnectionShot();
    return;
  }
  if (shot.open?.dialog === "ssh-host-key") {
    await openHostKeyShot();
  }
}

export async function runShot() {
  try {
    await openShot();
    await nextTick();
    await new Promise((resolve) => requestAnimationFrame(() => requestAnimationFrame(resolve)));
    document.documentElement.dataset.shotReady = "1";
  } catch (err) {
    document.documentElement.dataset.shotError = err instanceof Error ? err.message : String(err);
  }
}
