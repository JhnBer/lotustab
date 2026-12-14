import type { ImportFile, ImportResult } from "@/lib/wails";
import type { ImportShotState } from "@/shots/catalog";

/** Made-up file and statements: these pictures are published. */
export const IMPORT_FILE: ImportFile = {
  path: "~/Backups/shop_20261211.sql.gz",
  name: "shop_20261211.sql.gz",
  size: 48_712_396,
  canceled: false,
};

const RUNNING = {
  progress: {
    statements: 18_342,
    failed: 0,
    bytes: 21_004_288,
    totalBytes: IMPORT_FILE.size,
    statement:
      "INSERT INTO `order_items` (`id`, `order_id`, `product_id`, `quantity`, `price`) VALUES\n" +
      "(184201, 61377, 412, 2, 19.90),\n(184202, 61377, 87, 1, 249.00),\n(184203, 61378, 1290, 4, 7.50),…",
  },
  elapsedMs: 74_000,
};

const ERRORS: ImportResult = {
  statements: 4_127,
  failed: 2,
  stopped: false,
  canceled: false,
  bytes: IMPORT_FILE.size,
  durationMs: 162_000,
  errors: [
    {
      index: 1_288,
      statement:
        "INSERT INTO `customers` (`id`, `email`, `name`, `created_at`) VALUES\n" +
        "(5012, 'anna@example.com', 'Anna K.', '2026-03-02 10:14:00')",
      message: "Error 1062 (23000): Duplicate entry 'anna@example.com' for key 'customers.email'",
    },
    {
      index: 3_904,
      statement:
        "ALTER TABLE `orders` ADD CONSTRAINT `fk_orders_customer` FOREIGN KEY (`customer_id`) REFERENCES `customers` (`id`)",
      message:
        "Error 1452 (23000): Cannot add or update a child row: a foreign key constraint fails",
    },
  ],
};

export type ImportShotApi = {
  /** True once the dialog has a connection and its database list. */
  ready: () => boolean;
  setDatabase: (name: string) => void;
  setFile: (file: ImportFile) => void;
  showRunning: (progress: (typeof RUNNING)["progress"], elapsedMs: number) => void;
  showResult: (result: ImportResult) => void;
};

let api: ImportShotApi | null = null;
let bound: (() => void) | null = null;
const whenBound = new Promise<void>((resolve) => {
  bound = resolve;
});

export function bindImportShot(next: ImportShotApi) {
  api = next;
  bound?.();
}

export async function applyImportShot(
  state: ImportShotState,
  database: string,
  waitUntil: (ready: () => boolean, message: string) => Promise<void>,
) {
  await whenBound;
  const dialog = api;
  if (!dialog) {
    throw new Error("import dialog is not bound");
  }
  await waitUntil(dialog.ready, "import dialog did not load databases");
  dialog.setDatabase(database);
  dialog.setFile(IMPORT_FILE);
  if (state === "running") {
    dialog.showRunning(RUNNING.progress, RUNNING.elapsedMs);
  } else if (state === "errors") {
    dialog.showResult(ERRORS);
  }
}
