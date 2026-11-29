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
  | { dialog: "connection-edit" };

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
  { id: "table", open: { table: "public.products" } },
  { id: "export", open: { dialog: "export-data" } },
  { id: "connection", open: { dialog: "connection-edit" } },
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

export function asShotCall(entry: string | ShotCall): ShotCall {
  return typeof entry === "string" ? { id: entry } : entry;
}
