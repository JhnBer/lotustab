// Backend calls that videos click through: saving a connection, export and import with progress.
// Everything here is made up: these recordings are published.
import type {
  BatchExportRequest,
  CountTablesRequest,
  ExportPathResult,
  ExportResult,
  ImportFile,
  ImportRequest,
  ImportResult,
  OutputStatus,
  SaveProfileInput,
  TableRowCount,
} from "../../bindings/lotustab/internal/app/models";
import type { Profile } from "../../bindings/lotustab/internal/core/connection/models";
import { IMPORT_FILE } from "./importShot";

type Cancelable<T> = Promise<T> & { cancel: () => void };

/** Same as an event from Go: listeners registered with Events.On receive it. */
function emit(name: string, data: unknown) {
  const wails = (window as unknown as { _wails?: { dispatchWailsEvent?: (ev: unknown) => void } })._wails;
  wails?.dispatchWailsEvent?.({ name, data });
}

function cancelError(): Error {
  return Object.assign(new Error("canceled"), { name: "CancelError" });
}

/** Resolves after `ms`; cancel rejects like a canceled Wails call. */
export function later<T>(ms: number, value: T): Cancelable<T> {
  let timer: ReturnType<typeof setTimeout>;
  let reject: (err: Error) => void = () => {};
  const promise = new Promise<T>((resolve, fail) => {
    reject = fail;
    timer = setTimeout(() => resolve(value), ms);
  }) as Cancelable<T>;
  promise.cancel = () => {
    clearTimeout(timer);
    reject(cancelError());
  };
  return promise;
}

/** Calls `tick(0..1)` every 100 ms for `ms`, then resolves with `done()`. */
function progressRun<T>(ms: number, tick: (fraction: number) => void, done: () => T): Cancelable<T> {
  let timer: ReturnType<typeof setInterval>;
  let reject: (err: Error) => void = () => {};
  const started = performance.now();
  const promise = new Promise<T>((resolve, fail) => {
    reject = fail;
    timer = setInterval(() => {
      const fraction = Math.min(1, (performance.now() - started) / ms);
      tick(fraction);
      if (fraction >= 1) {
        clearInterval(timer);
        resolve(done());
      }
    }, 100);
  }) as Cancelable<T>;
  promise.cancel = () => {
    clearInterval(timer);
    reject(cancelError());
  };
  return promise;
}

// ---- Connections

export function saveProfile(profiles: Profile[], input: SaveProfileInput): Profile {
  const now = new Date().toISOString();
  const params: Record<string, string> = {};
  for (const [key, value] of Object.entries(input.params ?? {})) {
    // Like the real backend: secrets go to the keychain, not into the profile.
    if (value != null && !/password|passphrase/i.test(key)) {
      params[key] = value;
    }
  }
  const saved: Profile = {
    id: input.id || `video-${profiles.length + 1}`,
    name: input.name,
    driverId: input.driverId,
    params,
    color: input.color,
    createdAt: now,
    updatedAt: now,
  };
  const at = profiles.findIndex((profile) => profile.id === saved.id);
  if (at >= 0) {
    profiles[at] = saved;
  } else {
    profiles.push(saved);
  }
  return saved;
}

// ---- Export

/** Row counts for the demo tables; other names get a fixed count. */
const TABLE_ROWS: Record<string, number> = {
  orders: 184_512,
  order_items: 612_904,
  sessions: 9_431,
  users: 25_000,
};
const BYTES_PER_ROW = 142;
const EXPORT_MS = 4200;

function rowsFor(name: string, productTotal: number): number {
  if (name === "products") {
    return productTotal;
  }
  return TABLE_ROWS[name] ?? 12_000;
}

export function countTables(req: CountTablesRequest, productTotal: number): Cancelable<TableRowCount[]> {
  const counts = (req.tables ?? []).map((table) => ({
    schema: table.schema,
    name: table.name,
    rows: rowsFor(table.name, productTotal),
  }));
  return later(500, counts);
}

export function chooseExportPath(): Cancelable<ExportPathResult> {
  return later(150, { path: "", dir: "~/Exports", canceled: false });
}

export function checkOutput(): Cancelable<OutputStatus> {
  return later(0, { exists: false, hasFiles: false });
}

export function exportTables(req: BatchExportRequest, productTotal: number): Cancelable<ExportResult> {
  const tables = req.tables ?? [];
  const rows = tables.map((table) => rowsFor(table.name, productTotal));
  const total = rows.reduce((sum, n) => sum + n, 0);
  const ext = req.format === "sql" ? "sql" : req.format || "sql";
  const files = req.singleFile
    ? [`${req.outputDir}/${req.fileName}`]
    : tables.map((table) => `${req.outputDir}/${req.folderName}/${table.name}.${ext}${req.gzip ? ".gz" : ""}`);
  return progressRun(
    EXPORT_MS,
    (fraction) => {
      const done = Math.round(total * fraction);
      let before = 0;
      let index = 0;
      while (index < rows.length - 1 && before + rows[index] < done) {
        before += rows[index];
        index += 1;
      }
      const table = tables[index];
      emit("export:batch-progress", {
        tableIndex: index + 1,
        tableTotal: tables.length,
        tableName: table ? `${table.schema}.${table.name}` : "",
        tableRows: done - before,
        totalRows: done,
        totalBytes: done * BYTES_PER_ROW,
        query: table ? `SELECT * FROM "${table.schema}"."${table.name}"` : "",
      });
    },
    () => ({ files, rows: total, bytes: total * BYTES_PER_ROW, durationMs: EXPORT_MS, canceled: false }),
  );
}

// ---- Import

const IMPORT_MS = 4800;
const IMPORT_STATEMENTS = 41_276;
const IMPORT_SAMPLES = [
  "INSERT INTO `customers` (`id`, `email`, `name`, `created_at`) VALUES\n" +
    "(5012, 'anna@example.com', 'Anna K.', '2026-03-02 10:14:00'),…",
  "INSERT INTO `orders` (`id`, `customer_id`, `status`, `total`) VALUES\n" +
    "(61377, 5012, 'paid', 288.80),\n(61378, 4471, 'shipped', 30.00),…",
  "INSERT INTO `order_items` (`id`, `order_id`, `product_id`, `quantity`, `price`) VALUES\n" +
    "(184201, 61377, 412, 2, 19.90),\n(184202, 61377, 87, 1, 249.00),…",
];

export function chooseImportFile(): Cancelable<ImportFile> {
  return later(150, { ...IMPORT_FILE });
}

export function importSQL(_req: ImportRequest): Cancelable<ImportResult> {
  const size = IMPORT_FILE.size;
  return progressRun(
    IMPORT_MS,
    (fraction) => {
      emit("import:progress", {
        statements: Math.round(IMPORT_STATEMENTS * fraction),
        failed: 0,
        bytes: Math.round(size * fraction),
        totalBytes: size,
        statement: IMPORT_SAMPLES[Math.min(IMPORT_SAMPLES.length - 1, Math.floor(fraction * IMPORT_SAMPLES.length))],
      });
    },
    () => ({
      statements: IMPORT_STATEMENTS,
      failed: 0,
      errors: [],
      stopped: false,
      canceled: false,
      bytes: size,
      durationMs: IMPORT_MS,
    }),
  );
}
