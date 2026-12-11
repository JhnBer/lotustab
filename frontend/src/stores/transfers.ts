import { computed, ref } from "vue";
import { defineStore } from "pinia";

export type TransferStatus = "running" | "done" | "failed" | "canceled";

export type TransferKind = "export" | "import";

export type TransferRecord = {
  id: string;
  kind: TransferKind;
  /** Table, file or folder name shown in the list. */
  table: string;
  status: TransferStatus;
  /** Rows for exports; statements for imports. */
  rows: number;
  totalRows: number | null;
  bytes: number;
  /** Import only: file size, so progress reads as bytes of total. */
  totalBytes?: number;
  /** Import only: statements the server rejected. */
  failed?: number;
  startedAt: number;
  durationMs?: number;
  error?: string;
  files?: string[];
};

let seq = 0;

export const useTransfersStore = defineStore("transfers", () => {
  const records = ref<TransferRecord[]>([]);
  const runningCount = computed(
    () => records.value.filter((r) => r.status === "running").length,
  );

  function start(
    table: string,
    totalRows: number | null,
    extra: { kind?: TransferKind; totalBytes?: number } = {},
  ): string {
    const kind = extra.kind ?? "export";
    const id = `${kind}-${++seq}-${Date.now()}`;
    records.value.unshift({
      id,
      kind,
      totalBytes: extra.totalBytes,
      table,
      status: "running",
      rows: 0,
      totalRows,
      bytes: 0,
      startedAt: Date.now(),
    });
    return id;
  }

  function update(id: string, patch: { rows?: number; bytes?: number; failed?: number }) {
    const rec = records.value.find((r) => r.id === id);
    if (!rec || rec.status !== "running") {
      return;
    }
    if (patch.rows != null) {
      rec.rows = patch.rows;
    }
    if (patch.bytes != null) {
      rec.bytes = patch.bytes;
    }
    if (patch.failed != null) {
      rec.failed = patch.failed;
    }
  }

  function finish(
    id: string,
    result: {
      rows?: number;
      bytes?: number;
      failed?: number;
      files?: string[];
      canceled?: boolean;
      error?: string;
    },
  ) {
    const rec = records.value.find((r) => r.id === id);
    if (!rec) {
      return;
    }
    if (result.rows != null) {
      rec.rows = result.rows;
    }
    if (result.bytes != null) {
      rec.bytes = result.bytes;
    }
    if (result.failed != null) {
      rec.failed = result.failed;
    }
    rec.files = result.files ?? rec.files;
    rec.error = result.error ?? rec.error;
    rec.durationMs = Date.now() - rec.startedAt;
    rec.status = result.canceled ? "canceled" : "done";
  }

  function fail(id: string, error: string) {
    const rec = records.value.find((r) => r.id === id);
    if (!rec) {
      return;
    }
    rec.status = "failed";
    rec.error = error;
    rec.durationMs = Date.now() - rec.startedAt;
  }

  return { records, runningCount, start, update, finish, fail };
});
