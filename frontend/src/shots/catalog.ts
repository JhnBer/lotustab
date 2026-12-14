export type MenuId =
  | "connections"
  | "query"
  | "transfers"
  | "settings"
  | "settings/shortcuts"
  | "settings/about";

export type OpenAction =
  | { table: string }
  | { dialog: "export-data" }
  | { dialog: "import-data"; state: ImportShotState }
  | { dialog: "connection-edit" }
  | { dialog: "ssh-host-key" };

/** form: file chosen; running: progress; errors: finished with failed statements. */
export type ImportShotState = "form" | "running" | "errors";

export type Shot = {
  id: string;
  menu?: MenuId;
  open?: OpenAction;
};

export type ShotCall = {
  id: string;
  database?: string;
  tables?: string[];
  connectionTint?: boolean;
};

export const catalog: Shot[] = [
  { id: "settings", menu: "settings" },
  { id: "connections", menu: "connections" },
  { id: "table", open: { table: "public.products" } },
  { id: "export", open: { dialog: "export-data" } },
  { id: "import", open: { dialog: "import-data", state: "form" } },
  { id: "import-running", open: { dialog: "import-data", state: "running" } },
  { id: "import-errors", open: { dialog: "import-data", state: "errors" } },
  { id: "connection", open: { dialog: "connection-edit" } },
  { id: "host-key", open: { dialog: "ssh-host-key" } },
];

export function shotById(id: string): Shot | undefined {
  return catalog.find((shot) => shot.id === id);
}

export function menuPath(menu: MenuId): string {
  return `/${menu}`;
}

export function isExportShot(shot: Shot): boolean {
  return shot.open != null && "dialog" in shot.open && shot.open.dialog === "export-data";
}

export function isImportShot(shot: Shot | undefined): boolean {
  return shot?.open != null && "dialog" in shot.open && shot.open.dialog === "import-data";
}

export function asShotCall(entry: string | ShotCall): ShotCall {
  return typeof entry === "string" ? { id: entry } : entry;
}
