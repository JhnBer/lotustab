import type { TableInfo } from "@/lib/wails";

export const EXPORT_OUTPUT_DIR = "~/Exports";

type Waiter = {
  resolve: () => void;
  reject: (err: Error) => void;
};

export type ExportShotSpec = {
  tables?: string[];
  fileName: string;
  outputDir: string;
};

type ApplyApi = {
  tables: TableInfo[];
  tableKey: (table: TableInfo) => string;
  setExportFull: (value: boolean) => void;
  setSelected: (next: Record<string, boolean>) => void;
  setOutputDir: (dir: string) => void;
  setFileName: (name: string) => void;
};

let waiter: Waiter | null = null;
let spec: ExportShotSpec | null = null;

export function armExportShot(next: ExportShotSpec): Promise<void> {
  spec = next;
  return new Promise((resolve, reject) => {
    waiter = { resolve, reject };
  });
}

export function exportShotPending(): boolean {
  return waiter != null;
}

function finish(error?: string) {
  const current = waiter;
  waiter = null;
  spec = null;
  if (!current) {
    return;
  }
  if (error) {
    current.reject(new Error(error));
    return;
  }
  current.resolve();
}

export function applyExportShot(error: string | undefined, api: ApplyApi) {
  if (!waiter || !spec) {
    return;
  }
  if (error) {
    finish(error);
    return;
  }
  const armed = spec;
  api.setOutputDir(armed.outputDir);
  api.setFileName(armed.fileName);
  if (!armed.tables) {
    finish();
    return;
  }
  const known = new Set(api.tables.map((table) => `${table.schema}.${table.name}`));
  const missing = armed.tables.filter((name) => !known.has(name));
  if (missing.length > 0) {
    finish(`unknown table ${missing.join(", ")}`);
    return;
  }
  const want = new Set(armed.tables);
  const next: Record<string, boolean> = {};
  for (const table of api.tables) {
    next[api.tableKey(table)] = want.has(`${table.schema}.${table.name}`);
  }
  api.setExportFull(false);
  api.setSelected(next);
  finish();
}
