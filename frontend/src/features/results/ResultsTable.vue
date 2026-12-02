<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { useVirtualizer } from "@tanstack/vue-virtual";
import { ArrowDown, ArrowUp, ArrowUpDown } from "@lucide/vue";
import { Events, Window } from "@wailsio/runtime";
import { toast } from "@/lib/toast";
import { Spinner } from "@/components/ui/spinner";
import LotusLoader from "@/components/LotusLoader.vue";
import type { QueryResult } from "@/lib/wails";
import { ColumnWidthsService, WindowsService } from "@/lib/wails";
import { Button } from "@/components/ui/button";
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuTrigger,
} from "@/components/ui/context-menu";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import {
  ResizableHandle,
  ResizablePanel,
  ResizablePanelGroup,
} from "@/components/ui/resizable";
import { useClipboardText } from "@/composables/useClipboardText";
import { usePointerResize } from "@/composables/usePointerResize";
import {
  cellCopyDelimiters,
  cellRangeToJson,
  draftLookup,
  editInputText,
  insertIdOf,
  isNull,
  isRowDeleted,
  layoutVisualRows,
  rowsClipboardText,
  rowKey,
  selectedCellsClipboardText,
  selectedCellsToJson,
  type CellDraft,
} from "@/features/results/edits";
import { useSettingsStore } from "@/stores/settings";
import {
  columnSetKey,
  computeColumnWidths,
  DEFAULT_COL_WIDTH,
  isBinaryColumnType,
  MIN_COL_WIDTH,
} from "@/features/results/columnWidth";
import {
  newInspectorToken,
  valueToEditorText,
  type ValueInspectorPayload,
} from "@/features/results/valueInspector";
import ValueInspectorPanel from "@/features/results/ValueInspectorPanel.vue";
import { useTableSelection } from "@/features/results/useTableSelection";
import SelectionBorder from "@/features/results/SelectionBorder.vue";
import { errorMessage } from "@/lib/errors";

const ROW_HEIGHT = 28;
const ROW_NUM_WIDTH = 56;

/** When set, manual widths persist for this table scope across sessions. SQL results omit it. */
export type ColumnWidthScope = {
  database: string;
  schema?: string;
  table: string;
};

const { t } = useI18n();

function countNoun(n: number, one: string, many: string): string {
  return n === 1 ? t(one, { n }) : t(many, { n });
}

const props = withDefaults(
  defineProps<{
    result: QueryResult | null;
    error: string;
    running: boolean;
    sortable?: boolean;
    sortColumn?: string;
    sortDir?: string;
    emptyHint?: string;
    showStatus?: boolean;
    lotusLoader?: boolean;
    rowOffset?: number;
    editable?: boolean;
    edits?: CellDraft[];
    primaryKey?: string[];
    widthScope?: ColumnWidthScope | null;
  }>(),
  {
    sortable: false,
    sortColumn: "",
    sortDir: "",
    emptyHint: "",
    showStatus: true,
    lotusLoader: false,
    rowOffset: 0,
    editable: false,
    edits: () => [],
    primaryKey: () => [],
    widthScope: null,
  },
);

const emit = defineEmits<{
  sort: [column: string, dir: "asc" | "desc" | ""];
  edit: [rowIndex: number, column: string, value: unknown];
  editInsert: [insertId: string, column: string, value: unknown];
  deleteRow: [rowIndex: number];
  cloneRow: [rowIndex: number, afterIndex: number];
}>();

type ContextTarget =
  | { type: "row"; row: number }
  | { type: "column"; col: number }
  | { type: "cell"; row: number; col: number };

const columns = computed(() => props.result?.columns ?? []);
const rows = computed(() => props.result?.rows ?? []);
const visualList = computed(() =>
  layoutVisualRows(rows.value, columns.value, props.edits, props.primaryKey),
);
const allRows = computed(() => visualList.value.map((row) => row.values));
const autoWidths = ref<Record<string, number>>({});
const manualWidths = ref<Record<string, number>>({});
const sizedColumnKey = ref("");
const resizingColumn = ref<string | null>(null);
const scrollRef = ref<HTMLElement | null>(null);
const bodyRef = ref<HTMLElement | null>(null);
const editing = ref<{ row: number; col: number; start: string } | null>(null);
const editInput = ref("");
const settings = useSettingsStore();
const selection = useTableSelection();
const dragging = ref<"rows" | "cells" | null>(null);
const contextTarget = ref<ContextTarget | null>(null);
const selectedRowCount = computed(() => selection.selectedRows.value.size);
const setValueOpen = ref(false);
const setValueInput = ref("");
const selectedCellCount = computed(() => selection.cellSelectionList.value.length);
const inspector = ref<ValueInspectorPayload | null>(null);
const lastInspectorToken = ref("");
const sourceWindowName = ref("main");
let offValueHandoff: (() => void) | undefined;
let offValueDraft: (() => void) | undefined;
let widthLoadToken = 0;

function widthScopeKey(scope: ColumnWidthScope | null | undefined): string {
  if (!scope?.table) {
    return "";
  }
  return `${scope.database ?? ""}\0${scope.schema ?? ""}\0${scope.table}`;
}

async function loadPersistedWidths(scope: ColumnWidthScope | null | undefined) {
  const key = widthScopeKey(scope);
  if (!scope?.table || !key) {
    return;
  }
  const token = ++widthLoadToken;
  try {
    const saved = await ColumnWidthsService.GetTableWidths(
      scope.database ?? "",
      scope.schema ?? "",
      scope.table,
    );
    if (token !== widthLoadToken || widthScopeKey(props.widthScope) !== key) {
      return;
    }
    const next: Record<string, number> = {};
    for (const [name, width] of Object.entries(saved ?? {})) {
      if (typeof width === "number" && Number.isFinite(width) && width >= MIN_COL_WIDTH) {
        next[name] = Math.round(width);
      }
    }
    // In-session resize wins if the user dragged before the cache returned.
    manualWidths.value = { ...next, ...manualWidths.value };
  } catch {
    // Missing cache or IPC failure: keep autosize / in-session manual widths.
  }
}

function persistManualWidth(name: string, width: number) {
  const scope = props.widthScope;
  if (!scope?.table || !name) {
    return;
  }
  void ColumnWidthsService.SetTableColumnWidth(
    scope.database ?? "",
    scope.schema ?? "",
    scope.table,
    name,
    width,
  ).catch(() => {
    // Persistence is best-effort; autosize/manual state still works in-session.
  });
}

watch(
  () => props.result,
  () => {
    const key = columnSetKey(columns.value);
    if (!key) {
      sizedColumnKey.value = "";
      autoWidths.value = {};
      manualWidths.value = {};
      return;
    }
    if (key === sizedColumnKey.value) {
      return;
    }
    sizedColumnKey.value = key;
    manualWidths.value = {};
    autoWidths.value = computeColumnWidths(columns.value, rows.value);
    inspector.value = null;
    void loadPersistedWidths(props.widthScope);
  },
  { immediate: true },
);

watch(
  () => widthScopeKey(props.widthScope),
  (next, prev) => {
    if (next === prev) {
      return;
    }
    if (!sizedColumnKey.value) {
      return;
    }
    manualWidths.value = {};
    void loadPersistedWidths(props.widthScope);
  },
);

/** Keep an open inspector in sync when Cancel clears drafts or reload replaces rows. */
watch(
  () => {
    const current = inspector.value;
    if (!current) {
      return null;
    }
    return {
      row: current.row,
      col: current.col,
      edits: props.edits,
      result: props.result,
      editable: props.editable,
    };
  },
  () => {
    const current = inspector.value;
    if (!current) {
      return;
    }
    if (
      current.row < 0 ||
      current.col < 0 ||
      current.row >= allRows.value.length ||
      current.col >= columns.value.length
    ) {
      inspector.value = null;
      return;
    }
    const text = valueToEditorText(cellValue(current.row, current.col));
    const editable = props.editable && !isDeletedIndex(current.row);
    if (current.text === text && current.editable === editable) {
      return;
    }
    inspector.value = { ...current, text, editable };
  },
);

function colWidth(name: string) {
  return manualWidths.value[name] ?? autoWidths.value[name] ?? DEFAULT_COL_WIDTH;
}

const rowVirtualizer = useVirtualizer(
  computed(() => ({
    count: allRows.value.length,
    getScrollElement: () => scrollRef.value,
    estimateSize: () => ROW_HEIGHT,
    overscan: 10,
  })),
);

const columnVirtualizer = useVirtualizer(
  computed(() => ({
    count: columns.value.length,
    getScrollElement: () => scrollRef.value,
    estimateSize: (index: number) => colWidth(columns.value[index]?.name ?? ""),
    horizontal: true,
    paddingStart: ROW_NUM_WIDTH,
    overscan: 3,
  })),
);

const rowNumOffset = ref(props.rowOffset);

watch(
  () => props.result,
  () => {
    rowNumOffset.value = props.rowOffset;
    selection.clear();
  },
);

let prevColumnKey = columnSetKey(columns.value);

watch(
  () => props.result,
  () => {
    const nextKey = columnSetKey(columns.value);
    const colsChanged = nextKey !== prevColumnKey;
    prevColumnKey = nextKey;
    rowVirtualizer.value.scrollToOffset(0);
    const scroller = scrollRef.value;
    if (scroller) {
      scroller.scrollTop = 0;
      if (colsChanged) {
        scroller.scrollLeft = 0;
        columnVirtualizer.value.scrollToOffset(0);
      }
    }
  },
  { flush: "post" },
);

watch([autoWidths, manualWidths], () => {
  columnVirtualizer.value.measure();
});

const virtualRows = computed(() => rowVirtualizer.value.getVirtualItems());
const totalSize = computed(() => rowVirtualizer.value.getTotalSize());
const virtualColumns = computed(() => columnVirtualizer.value.getVirtualItems());
const colTotalSize = computed(() => columnVirtualizer.value.getTotalSize());
const padLeft = computed(() => {
  const first = virtualColumns.value[0];
  return first ? Math.max(0, first.start - ROW_NUM_WIDTH) : 0;
});
const padRight = computed(() => {
  const last = virtualColumns.value.at(-1);
  return last ? colTotalSize.value - last.end : 0;
});

const draftMap = computed(() => {
  const map = new Map<string, Record<string, unknown>>();
  for (const edit of props.edits) {
    if (edit.kind === "delete" || edit.kind === "insert") {
      continue;
    }
    if (!edit.key) {
      continue;
    }
    map.set(draftLookup(edit.key), edit.cells ?? {});
  }
  return map;
});

const { writeClipboard } = useClipboardText();

const { start: startResize } = usePointerResize<{ name: string; startWidth: number }>({
  onMove(event, drag) {
    const next = Math.max(MIN_COL_WIDTH, drag.startWidth + (event.clientX - drag.startX));
    manualWidths.value = { ...manualWidths.value, [drag.name]: next };
    resizingColumn.value = drag.name;
  },
  onEnd() {
    const name = resizingColumn.value;
    resizingColumn.value = null;
    if (!name) {
      return;
    }
    const width = manualWidths.value[name];
    if (typeof width === "number") {
      persistManualWidth(name, width);
    }
  },
});

function onStartResize(event: PointerEvent, name: string) {
  resizingColumn.value = name;
  startResize(event, { name, startWidth: colWidth(name) });
}

function cellText(value: unknown): string {
  if (isNull(value)) {
    return "NULL";
  }
  if (isEmptyStringValue(value)) {
    return "empty string";
  }
  if (typeof value === "object") {
    return JSON.stringify(value);
  }
  return String(value);
}

function isEmptyStringValue(value: unknown) {
  return value === "" || value === "''";
}

function isPlaceholderValue(value: unknown) {
  return isNull(value) || isEmptyStringValue(value);
}

function isInsertIndex(rowIndex: number) {
  return Boolean(visualList.value[rowIndex]?.draft);
}

function originalValue(rowIndex: number, colIndex: number) {
  const liveIndex = visualList.value[rowIndex]?.liveIndex;
  if (liveIndex == null) {
    return undefined;
  }
  return rows.value[liveIndex]?.[colIndex];
}

function cellValue(rowIndex: number, colIndex: number) {
  const name = columns.value[colIndex]?.name;
  const visual = visualList.value[rowIndex];
  if (visual?.draft) {
    return visual.draft.cells[name ?? ""] ?? null;
  }
  if (!name) {
    return originalValue(rowIndex, colIndex);
  }
  const liveIndex = visual?.liveIndex;
  const liveRow = liveIndex != null ? rows.value[liveIndex] : undefined;
  const key = rowKey(liveRow, columns.value, props.primaryKey);
  if (!key) {
    return originalValue(rowIndex, colIndex);
  }
  const cells = draftMap.value.get(draftLookup(key));
  if (cells && Object.prototype.hasOwnProperty.call(cells, name)) {
    return cells[name];
  }
  return originalValue(rowIndex, colIndex);
}

function isDirty(rowIndex: number, colIndex: number) {
  if (isInsertIndex(rowIndex)) {
    return false;
  }
  const name = columns.value[colIndex]?.name;
  if (!name) {
    return false;
  }
  const liveIndex = visualList.value[rowIndex]?.liveIndex;
  const liveRow = liveIndex != null ? rows.value[liveIndex] : undefined;
  const key = rowKey(liveRow, columns.value, props.primaryKey);
  if (!key) {
    return false;
  }
  const cells = draftMap.value.get(draftLookup(key));
  return Boolean(cells && Object.prototype.hasOwnProperty.call(cells, name));
}

function isDeletedIndex(rowIndex: number) {
  if (isInsertIndex(rowIndex)) {
    return false;
  }
  const liveIndex = visualList.value[rowIndex]?.liveIndex;
  const liveRow = liveIndex != null ? rows.value[liveIndex] : undefined;
  const key = rowKey(liveRow, columns.value, props.primaryKey);
  return isRowDeleted(props.edits, key);
}

function rowStateClass(rowIndex: number) {
  if (isInsertIndex(rowIndex)) {
    return "bg-emerald-500/10";
  }
  if (isDeletedIndex(rowIndex)) {
    return "bg-destructive/10 opacity-60";
  }
  return "";
}

function cellHighlightClass(rowIndex: number, colIndex: number) {
  if (selection.isCellSelected(rowIndex, colIndex)) {
    return "bg-primary/10";
  }
  return isDirty(rowIndex, colIndex)
    ? "bg-yellow-500/15 ring-yellow-500 hover:bg-yellow-500/25 ring-1 ring-inset"
    : "hover:bg-muted/50";
}

function isRowsMode() {
  return selection.mode.value === "rows";
}

function hasToggleModifier(event: PointerEvent | KeyboardEvent | MouseEvent) {
  return event.metaKey || event.ctrlKey || event.getModifierState("Meta") || event.getModifierState("Control");
}

const toggleModifierHeld = ref(false);

function isToggleModifierKey(event: KeyboardEvent) {
  return event.key === "Meta" || event.key === "Control";
}

function syncToggleModifier(event: KeyboardEvent) {
  if (!isToggleModifierKey(event)) {
    toggleModifierHeld.value = false;
    return;
  }
  toggleModifierHeld.value = event.type === "keydown";
}

function clearToggleModifier() {
  toggleModifierHeld.value = false;
}

function parseInspectorPayload(raw: string | null | undefined): ValueInspectorPayload | null {
  if (!raw) {
    return null;
  }
  try {
    return JSON.parse(raw) as ValueInspectorPayload;
  } catch {
    return null;
  }
}

function buildInspectorPayload(row: number, col: number, token?: string): ValueInspectorPayload | null {
  const column = columns.value[col];
  if (!column) {
    return null;
  }
  const value = cellValue(row, col);
  const baseline = originalValue(row, col);
  return {
    token: token ?? newInspectorToken(),
    sourceWindow: sourceWindowName.value,
    columnName: column.name,
    columnType: column.type ?? "",
    text: valueToEditorText(value),
    baselineText: valueToEditorText(baseline),
    editable: props.editable && !isDeletedIndex(row),
    row,
    col,
  };
}

function applyInspectorDraft(draft: ValueInspectorPayload, opts?: { openPanel?: boolean }) {
  lastInspectorToken.value = draft.token;
  if (opts?.openPanel) {
    inspector.value = {
      ...draft,
      baselineText: draft.baselineText ?? "",
    };
  }
  if (!draft.editable) {
    return;
  }
  const name = columns.value[draft.col]?.name;
  if (name) {
    emitCellChange(draft.row, name, draft.text);
  }
}

function openInspector(row: number, col: number) {
  const next = buildInspectorPayload(row, col, inspector.value?.token || lastInspectorToken.value || undefined);
  if (!next) {
    return;
  }
  lastInspectorToken.value = next.token;
  inspector.value = next;
  selection.selectCell(row, col);
}

function closeInspector() {
  inspector.value = null;
}

function onInspectorText(text: string) {
  const current = inspector.value;
  if (!current || !current.editable) {
    return;
  }
  inspector.value = { ...current, text };
  const name = columns.value[current.col]?.name;
  if (name) {
    emitCellChange(current.row, name, text);
  }
}

function onInspectorCancel() {
  const current = inspector.value;
  if (!current || !current.editable) {
    return;
  }
  const baseline = current.baselineText ?? "";
  inspector.value = { ...current, text: baseline };
  const name = columns.value[current.col]?.name;
  if (name) {
    emitCellChange(current.row, name, baseline);
  }
}

async function applyReturnedInspector(returned: ValueInspectorPayload) {
  applyInspectorDraft(returned, { openPanel: true });
}

async function openInspectorWindow() {
  const current = inspector.value;
  if (!current) {
    return;
  }
  try {
    sourceWindowName.value = await Window.Name();
  } catch {
    sourceWindowName.value = "main";
  }
  const payload: ValueInspectorPayload = {
    ...current,
    baselineText: current.baselineText ?? valueToEditorText(originalValue(current.row, current.col)),
    sourceWindow: sourceWindowName.value,
    token: current.token || newInspectorToken(),
  };
  lastInspectorToken.value = payload.token;
  inspector.value = payload;
  try {
    await WindowsService.OpenValueWindow(
      payload.token,
      payload.columnName || "Value",
      JSON.stringify(payload),
    );
    inspector.value = null;
  } catch (err) {
    toast.error(errorMessage(err), { copy: true });
  }
}

function isJsonColumnType(type: string | undefined | null): boolean {
  return !!type && /\bjsonb?\b/i.test(type);
}

/** Binary always opens the side view. JSON does too, unless the length setting applies to it. */
function shouldOpenSideView(type: string | undefined | null, value: unknown): boolean {
  if (isBinaryColumnType(type)) {
    return true;
  }
  if (isJsonColumnType(type) && !settings.applySideViewLengthToJson) {
    return true;
  }
  return editInputText(value).length > settings.sideViewMinTextLength;
}

function onCellDoubleClick(row: number, col: number) {
  const column = columns.value[col];
  const value = cellValue(row, col);
  if (shouldOpenSideView(column?.type, value)) {
    openInspector(row, col);
    return;
  }
  startEdit(row, col);
}

onMounted(() => {
  window.addEventListener("keydown", syncToggleModifier);
  window.addEventListener("keydown", onCopyKey);
  window.addEventListener("keyup", syncToggleModifier);
  window.addEventListener("paste", onPaste);
  window.addEventListener("blur", clearToggleModifier);
  void Window.Name()
    .then((name) => {
      sourceWindowName.value = name || "main";
    })
    .catch(() => {
      sourceWindowName.value = "main";
    });
  offValueHandoff = Events.On("value:handoff", () => {
    void (async () => {
      const token = lastInspectorToken.value;
      if (!token) {
        return;
      }
      const returned = parseInspectorPayload(await WindowsService.TakeValueReturn(token));
      if (returned) {
        await applyReturnedInspector(returned);
      }
    })();
  });
  offValueDraft = Events.On("value:draft", () => {
    void (async () => {
      const token = lastInspectorToken.value;
      if (!token) {
        return;
      }
      const draft = parseInspectorPayload(await WindowsService.TakeValueDraft(token));
      if (draft) {
        // Keep the side panel closed while the detached window owns the editor.
        applyInspectorDraft(draft, { openPanel: false });
      }
    })();
  });
});

onBeforeUnmount(() => {
  window.removeEventListener("keydown", syncToggleModifier);
  window.removeEventListener("keydown", onCopyKey);
  window.removeEventListener("keyup", syncToggleModifier);
  window.removeEventListener("paste", onPaste);
  window.removeEventListener("blur", clearToggleModifier);
  offValueHandoff?.();
  offValueDraft?.();
});

function selectionEdges(row: number, col: number) {
  const lastCol = columns.value.length - 1;

  const rr = selection.selectedRowRange.value;
  if (rr && row >= rr.lo && row <= rr.hi) {
    const isGutter = col === -1;
    return {
      top: row === rr.lo,
      bottom: row === rr.hi,
      left: isGutter,
      right: !isGutter && col === lastCol,
    };
  }

  if (col === -1) {
    return null;
  }
  return selection.cellBorders(row, col);
}

function rowInSelection(row: number) {
  if (selection.isRowSelected(row)) {
    return true;
  }
  return virtualColumns.value.some((col) => selection.isCellSelected(row, col.index));
}

type SortDir = "asc" | "desc" | "";

function currentSortDir(name: string): SortDir {
  if (!props.sortable || props.sortColumn !== name) {
    return "";
  }
  return props.sortDir === "asc" || props.sortDir === "desc" ? props.sortDir : "";
}

function setSort(name: string, dir: SortDir) {
  if (props.sortable && name) {
    emit("sort", name, dir);
  }
}

function cycleSort(name: string) {
  const next: Record<SortDir, SortDir> = { "": "asc", asc: "desc", desc: "" };
  setSort(name, next[currentSortDir(name)]);
}

function selectColumn(col: number) {
  const last = allRows.value.length - 1;
  if (last < 0) {
    return;
  }
  selection.selectCell(0, col);
  selection.extendCellTo(last, col);
}

function isColumnSelected(col: number) {
  const last = allRows.value.length - 1;
  return last >= 0 && selection.isCellSelected(0, col) && selection.isCellSelected(last, col);
}

function onHeaderClick(event: MouseEvent, col: number) {
  if (event.button !== 0) {
    return;
  }
  if (editing.value) {
    commitEdit();
  }
  selectColumn(col);
}

function rowIndexAtClientY(y: number) {
  const body = bodyRef.value;
  const count = allRows.value.length;
  if (!body || count === 0) {
    return null;
  }
  const index = Math.floor((y - body.getBoundingClientRect().top) / ROW_HEIGHT);
  return Math.max(0, Math.min(count - 1, index));
}

function colIndexAtClientX(x: number) {
  const scroller = scrollRef.value;
  const cols = columns.value;
  if (!scroller || cols.length === 0) {
    return null;
  }
  let offset = scroller.scrollLeft + (x - scroller.getBoundingClientRect().left) - ROW_NUM_WIDTH;
  if (offset < 0) {
    return 0;
  }
  for (let i = 0; i < cols.length; i++) {
    offset -= colWidth(cols[i]?.name ?? "");
    if (offset < 0) {
      return i;
    }
  }
  return cols.length - 1;
}

function stopDrag() {
  if (!dragging.value) {
    return;
  }
  dragging.value = null;
  document.body.style.userSelect = "";
  window.removeEventListener("pointermove", onDragMove);
  window.removeEventListener("pointerup", stopDrag);
  window.removeEventListener("pointercancel", stopDrag);
}

function startDrag(kind: "rows" | "cells") {
  if (!dragging.value) {
    document.body.style.userSelect = "none";
    window.addEventListener("pointermove", onDragMove);
    window.addEventListener("pointerup", stopDrag);
    window.addEventListener("pointercancel", stopDrag);
  }
  dragging.value = kind;
}

function onDragMove(event: PointerEvent) {
  if (dragging.value === "rows") {
    const row = rowIndexAtClientY(event.clientY);
    if (row != null) {
      selection.extendRowTo(row);
    }
    return;
  }
  if (dragging.value === "cells") {
    const row = rowIndexAtClientY(event.clientY);
    const col = colIndexAtClientX(event.clientX);
    if (row != null && col != null) {
      selection.extendCellTo(row, col);
    }
  }
}

function onRowPointerDown(event: PointerEvent, rowIndex: number) {
  if (event.button !== 0) {
    return;
  }
  event.preventDefault();
  if (event.shiftKey) {
    selection.extendRowTo(rowIndex);
  } else {
    selection.selectRow(rowIndex);
  }
  startDrag("rows");
}

function onGridMouseDown(event: MouseEvent) {
  if (event.button !== 0) {
    return;
  }
  const target = event.target;
  if (target instanceof Element && target.closest("input, textarea")) {
    return;
  }
  event.preventDefault();
}

function onGridSelectStart(event: Event) {
  const target = event.target;
  if (target instanceof Element && target.closest("input, textarea")) {
    return;
  }
  event.preventDefault();
}

function onCellPointerDown(event: PointerEvent, rowIndex: number, colIndex: number) {
  if (event.button !== 0) {
    return;
  }
  if ((event.target as HTMLElement | null)?.closest("input")) {
    return;
  }
  event.preventDefault();
  if (hasToggleModifier(event) || toggleModifierHeld.value) {
    selection.toggleCell(rowIndex, colIndex);
    return;
  }
  if (event.shiftKey) {
    selection.extendCellTo(rowIndex, colIndex);
  } else {
    selection.selectCell(rowIndex, colIndex);
  }
  startDrag("cells");
}

function gridIsVisible() {
  const el = scrollRef.value;
  if (!el) {
    return false;
  }
  return getComputedStyle(el).visibility !== "hidden";
}

function isCopyTypingTarget(target: EventTarget | null) {
  if (!(target instanceof HTMLElement)) {
    return false;
  }
  if (target.isContentEditable) {
    return true;
  }
  return Boolean(target.closest("input, textarea, .cm-editor"));
}

function onCopyKey(event: KeyboardEvent) {
  const key = event.key.toLowerCase();
  if ((key !== "c" && key !== "x") || event.altKey || event.shiftKey) {
    return;
  }
  if (!(event.metaKey || event.ctrlKey)) {
    return;
  }
  if (isCopyTypingTarget(event.target)) {
    return;
  }
  if (!gridIsVisible() || selection.mode.value === "none") {
    return;
  }
  if (key === "c") {
    event.preventDefault();
    void copySelection(false);
    return;
  }
  if (!selectionEditable()) {
    return;
  }
  event.preventDefault();
  void cutSelection();
}

function onPaste(event: ClipboardEvent) {
  if (isCopyTypingTarget(event.target)) {
    return;
  }
  if (!gridIsVisible() || selection.mode.value === "none" || !selectionEditable()) {
    return;
  }
  const text = event.clipboardData?.getData("text/plain");
  if (text == null) {
    return;
  }
  event.preventDefault();
  applyValueToSelection(text);
}

onBeforeUnmount(stopDrag);

function emitCellChange(rowIndex: number, column: string, value: unknown) {
  const visual = visualList.value[rowIndex];
  if (visual?.draft) {
    emit("editInsert", insertIdOf(visual.draft), column, value);
    return;
  }
  if (visual?.liveIndex == null) {
    return;
  }
  emit("edit", visual.liveIndex, column, value);
}

function commitEdit() {
  const session = editing.value;
  if (!session) {
    return;
  }
  editing.value = null;
  const name = columns.value[session.col]?.name;
  if (!name || editInput.value === session.start) {
    return;
  }
  emitCellChange(session.row, name, editInput.value);
}

function cancelEdit() {
  editing.value = null;
}

function startEdit(row: number, col: number) {
  if (!props.editable || isDeletedIndex(row)) {
    return;
  }
  if (editing.value) {
    commitEdit();
  }
  const start = editInputText(cellValue(row, col));
  editing.value = { row, col, start };
  editInput.value = start;
  void nextTick(() => {
    scrollRef.value?.querySelector("input")?.focus();
  });
}

function isEditing(row: number, col: number) {
  return editing.value?.row === row && editing.value?.col === col;
}

watch(virtualRows, (items) => {
  if (editing.value && !items.some((item) => item.index === editing.value?.row)) {
    commitEdit();
  }
});

function selectedRowIndexes() {
  return [...selection.selectedRows.value].sort((a, b) => a - b);
}

function extractGrid(r1: number, r2: number, c1: number, c2: number) {
  const names: string[] = [];
  for (let c = c1; c <= c2; c++) {
    names.push(columns.value[c]?.name ?? "");
  }
  const grid: unknown[][] = [];
  for (let r = r1; r <= r2; r++) {
    const row: unknown[] = [];
    for (let c = c1; c <= c2; c++) {
      row.push(cellValue(r, c));
    }
    grid.push(row);
  }
  return { names, grid };
}

function selectedCellsByRow() {
  const cells = selection.cellSelectionList.value
    .map((cell) => ({
      row: cell.row,
      col: cell.col,
      name: columns.value[cell.col]?.name ?? "",
      value: cellValue(cell.row, cell.col) ?? null,
    }))
    .sort((a, b) => a.row - b.row || a.col - b.col);
  const groups: { row: number; name: string; value: unknown }[][] = [];
  for (const cell of cells) {
    const last = groups.at(-1);
    if (!last || last[0]!.row !== cell.row) {
      groups.push([cell]);
    } else {
      last.push(cell);
    }
  }
  return groups;
}

function onContextMenu(event: MouseEvent) {
  const headEl = (event.target as HTMLElement | null)?.closest("[data-col-header]");
  if (headEl instanceof HTMLElement) {
    const col = Number(headEl.dataset.col);
    contextTarget.value = { type: "column", col };
    if (!isColumnSelected(col) || selection.selectedKeys.value.size !== allRows.value.length) {
      selectColumn(col);
    }
    return;
  }
  const rowEl = (event.target as HTMLElement | null)?.closest("[data-row-num]");
  if (rowEl instanceof HTMLElement) {
    const row = Number(rowEl.dataset.row);
    contextTarget.value = { type: "row", row };
    if (!selection.isRowSelected(row)) {
      selection.selectRow(row);
    }
    return;
  }
  const cellEl = (event.target as HTMLElement | null)?.closest("[data-cell]");
  if (cellEl instanceof HTMLElement) {
    const row = Number(cellEl.dataset.row);
    const col = Number(cellEl.dataset.col);
    contextTarget.value = { type: "cell", row, col };
    if (!selection.isCellSelected(row, col)) {
      selection.selectCell(row, col);
    }
    return;
  }
  contextTarget.value = null;
}

async function copySelection(asJson: boolean): Promise<boolean> {
  if (selection.mode.value === "rows") {
    const indexes = selectedRowIndexes();
    const last = indexes.at(-1);
    if (indexes[0] == null || last == null) {
      return false;
    }
    const extracted = extractGrid(indexes[0], last, 0, columns.value.length - 1);
    return writeClipboard(
      asJson ? cellRangeToJson(extracted.names, extracted.grid) : rowsClipboardText(extracted.grid),
    );
  }
  const groups = selectedCellsByRow();
  if (groups.length === 0) {
    return false;
  }
  if (asJson) {
    return writeClipboard(selectedCellsToJson(groups.map((row) => row.map(({ name, value }) => ({ name, value })))));
  }
  const delimiters = cellCopyDelimiters({
    layout: settings.cellCopyLayout,
    useCustomCellDelimiter: settings.useCustomCellDelimiter,
    useCustomRowDelimiter: settings.useCustomRowDelimiter,
    customCellDelimiter: settings.customCellDelimiter,
    customRowDelimiter: settings.customRowDelimiter,
  });
  return writeClipboard(
    selectedCellsClipboardText(
      groups.map((row) => row.map((cell) => cell.value)),
      delimiters,
    ),
  );
}

async function cutSelection() {
  if (!selectionEditable()) {
    return;
  }
  if (!(await copySelection(false))) {
    return;
  }
  setNullSelection();
}

function cloneContextRows() {
  const indexes = selectedRowIndexes();
  const after = indexes.at(-1);
  if (after == null) {
    return;
  }
  for (const row of indexes) {
    emit("cloneRow", row, after);
  }
}

type RowDeleteState = "all-live" | "all-deleted" | "mixed";

function selectedRowDeleteState(): RowDeleteState {
  const applicable = selectedRowIndexes().filter((row) => !isInsertIndex(row));
  if (applicable.length === 0) {
    return "all-live";
  }
  const deletedCount = applicable.filter(isDeletedIndex).length;
  if (deletedCount === 0) {
    return "all-live";
  }
  if (deletedCount === applicable.length) {
    return "all-deleted";
  }
  return "mixed";
}

function deleteSelectedLiveRows() {
  for (const row of selectedRowIndexes().toReversed()) {
    if (!isDeletedIndex(row)) {
      emit("deleteRow", row);
    }
  }
}

function restoreSelectedDeletedRows() {
  for (const row of selectedRowIndexes().toReversed()) {
    if (isDeletedIndex(row)) {
      emit("deleteRow", row);
    }
  }
}

function applyValueToSelection(value: unknown) {
  if (!props.editable) {
    return;
  }
  if (selection.mode.value === "rows") {
    for (const row of selectedRowIndexes()) {
      if (isDeletedIndex(row)) {
        continue;
      }
      for (const column of columns.value) {
        emitCellChange(row, column.name, value);
      }
    }
    return;
  }
  for (const cell of selection.cellSelectionList.value) {
    if (isDeletedIndex(cell.row)) {
      continue;
    }
    const name = columns.value[cell.col]?.name;
    if (name) {
      emitCellChange(cell.row, name, value);
    }
  }
}

function setNullSelection() {
  applyValueToSelection(null);
}

function openSetValue() {
  setValueInput.value = "";
  void nextTick(() => {
    setValueOpen.value = true;
  });
}

function setValueSelection() {
  applyValueToSelection(setValueInput.value);
  setValueOpen.value = false;
  setValueInput.value = "";
}

function selectionEditable() {
  if (!props.editable) {
    return false;
  }
  if (selection.mode.value === "rows") {
    return selectedRowIndexes().some((row) => !isDeletedIndex(row));
  }
  return selection.cellSelectionList.value.some((cell) => !isDeletedIndex(cell.row));
}

async function pasteSelection() {
  if (!selectionEditable()) {
    return;
  }
  try {
    applyValueToSelection(await navigator.clipboard.readText());
  } catch {
    // clipboard may be denied in the webview
  }
}

type CellMenuSelection = "single" | "multiple";

type CellMenuItem = {
  id: string;
  label: string;
  /** Omit to show for any selection size. */
  selection?: CellMenuSelection;
  disabled?: boolean;
  separatorBefore?: boolean;
  action: () => void;
};

function matchesCellSelection(kind: CellMenuSelection | undefined) {
  if (!kind) {
    return true;
  }
  if (kind === "single") {
    return selectedCellCount.value === 1;
  }
  return selectedCellCount.value > 1;
}

const cellMenuItems = computed((): CellMenuItem[] => {
  const target = contextTarget.value;
  const cell = target?.type === "cell" ? target : null;
  const canEditCell = props.editable && cell != null && !isDeletedIndex(cell.row);
  const items: CellMenuItem[] = [
    {
      id: "copy",
      label: t("common.copy"),
      action: () => {
        void copySelection(false);
      },
    },
    {
      id: "copy-json",
      label: t("results.copyJson"),
      action: () => {
        void copySelection(true);
      },
    },
    {
      id: "open-value",
      label: t("results.openValue"),
      selection: "single",
      action: () => {
        if (cell) {
          openInspector(cell.row, cell.col);
        }
      },
    },
    {
      id: "edit",
      label: t("common.edit"),
      selection: "single",
      disabled: !canEditCell,
      action: () => {
        if (cell) {
          startEdit(cell.row, cell.col);
        }
      },
    },
    {
      id: "set-null",
      label: t("results.setNull"),
      separatorBefore: true,
      disabled: !selectionEditable(),
      action: setNullSelection,
    },
    {
      id: "set-value",
      label: t("results.setValue"),
      disabled: !selectionEditable(),
      action: openSetValue,
    },
    {
      id: "paste",
      label: t("results.paste"),
      disabled: !selectionEditable(),
      action: () => {
        void pasteSelection();
      },
    },
  ];
  return items.filter((item) => matchesCellSelection(item.selection));
});
</script>

<template>
  <div class="flex h-full min-h-0 flex-col">
    <div v-if="running && !result" class="text-muted-foreground flex flex-1 items-center justify-center p-4">
      <LotusLoader v-if="lotusLoader" class="size-8" :label="t('results.loading')" />
      <Spinner v-else />
    </div>
    <div v-else-if="error" class="text-destructive overflow-auto p-4 font-mono text-sm whitespace-pre-wrap">
      {{ error }}
    </div>
    <div v-else-if="!result" class="text-muted-foreground p-4 text-sm">
      {{ emptyHint || t('query.runHint') }}
    </div>
    <template v-else>
      <div v-if="showStatus" class="text-muted-foreground flex items-center justify-between border-b px-3 py-2 text-xs">
        <span>
          {{ countNoun(rows.length, 'common.rowOne', 'common.rowMany') }}
          <span v-if="result.truncated"> {{ t('common.truncated') }}</span>
        </span>
        <span>{{ t('common.durationMs', { n: result.durationMs }) }}<template v-if="result.affectedKnown"> · {{ t('common.affected', { n: result.rowsAffected }) }}</template></span>
      </div>
      <div v-if="columns.length === 0" class="text-muted-foreground p-4 text-sm">
        <template v-if="result.affectedKnown">
          {{ t('results.statementDoneAffected', { affected: countNoun(result.rowsAffected, 'common.affectedOne', 'common.affectedMany') }) }}
        </template>
        <template v-else>{{ t('results.statementDone') }}</template>
      </div>
      <div v-else class="relative min-h-0 flex-1">
        <ResizablePanelGroup direction="horizontal" class="h-full">
          <ResizablePanel
            :default-size="inspector ? 62 : 100"
            :min-size="40"
            class="min-w-0"
          >
            <div class="relative h-full min-h-0">
        <ContextMenu>
          <div
            ref="scrollRef"
            class="absolute inset-0 overflow-auto select-none"
            @mousedown="onGridMouseDown"
            @selectstart="onGridSelectStart"
            @contextmenu.capture="onContextMenu"
          >
            <ContextMenuTrigger as-child>
              <div
                role="table"
                class="text-sm select-none"
                :style="{ width: `${colTotalSize}px` }"
              >
                <div
                  role="row"
                  class="bg-background sticky top-0 z-30 flex border-b"
                >
                  <div
                    role="columnheader"
                    class="bg-background text-muted-foreground sticky left-0 z-40 box-border flex flex-none items-center justify-center border-r px-1 py-2 font-medium"
                    :style="{ width: `${ROW_NUM_WIDTH}px` }"
                  >
                    #
                  </div>
                  <div
                    v-if="padLeft"
                    aria-hidden="true"
                    class="flex-none"
                    :style="{ width: `${padLeft}px` }"
                  />
                  <div
                    v-for="col in virtualColumns"
                    :key="col.index"
                    role="columnheader"
                    data-col-header
                    :data-col="col.index"
                    class="relative box-border flex-none cursor-pointer overflow-hidden px-2 py-2 select-none"
                    :class="isColumnSelected(col.index) ? 'bg-primary/10' : 'hover:bg-muted/60'"
                    :style="{ width: `${col.size}px` }"
                    @click="onHeaderClick($event, col.index)"
                  >
                    <div class="min-w-0" :class="sortable ? 'pr-7' : 'pr-2'">
                      <div class="truncate font-medium">{{ columns[col.index]?.name }}</div>
                      <div class="text-muted-foreground/60 truncate text-[10px] leading-none font-normal">
                        {{ columns[col.index]?.type }}
                      </div>
                    </div>
                    <button
                      v-if="sortable"
                      type="button"
                      class="hover:bg-muted absolute top-1/2 right-2 z-10 flex size-5 -translate-y-1/2 items-center justify-center rounded"
                      :class="currentSortDir(columns[col.index]?.name ?? '') ? 'text-foreground' : 'text-muted-foreground opacity-40 hover:opacity-100'"
                      :aria-label="t('results.sortColumn')"
                      @pointerdown.stop
                      @click.stop="cycleSort(columns[col.index]?.name ?? '')"
                    >
                      <ArrowUp v-if="currentSortDir(columns[col.index]?.name ?? '') === 'asc'" class="size-3" />
                      <ArrowDown v-else-if="currentSortDir(columns[col.index]?.name ?? '') === 'desc'" class="size-3" />
                      <ArrowUpDown v-else class="size-3" />
                    </button>
                    <span
                      class="hover:bg-border absolute inset-y-0 right-0 z-10 w-1.5 cursor-col-resize"
                      @pointerdown="onStartResize($event, columns[col.index]?.name ?? '')"
                      @click.stop
                    />
                  </div>
                  <div
                    v-if="padRight"
                    aria-hidden="true"
                    class="flex-none"
                    :style="{ width: `${padRight}px` }"
                  />
                </div>
                <div
                  ref="bodyRef"
                  class="relative"
                  :style="{ height: `${totalSize}px` }"
                >
                  <div
                    class="bg-background sticky left-0 z-20 border-r"
                    :style="{ width: `${ROW_NUM_WIDTH}px`, height: `${totalSize}px` }"
                  >
                    <div
                      v-for="item in virtualRows"
                      :key="item.index"
                      role="cell"
                      data-row-num
                      :data-row="item.index"
                      class="text-muted-foreground absolute top-0 left-0 box-border flex cursor-pointer items-center justify-center border-b px-1 font-mono text-xs"
                      :class="[
                        rowStateClass(item.index),
                        selection.isRowSelected(item.index) ? 'text-foreground' : '',
                        rowInSelection(item.index) ? 'z-10' : '',
                      ]"
                      :style="{
                        width: `${ROW_NUM_WIDTH}px`,
                        height: `${item.size}px`,
                        transform: `translateY(${item.start}px)`,
                      }"
                      @pointerdown="onRowPointerDown($event, item.index)"
                    >
                      <template v-for="e in [selectionEdges(item.index, -1)]" :key="0">
                        <SelectionBorder v-if="e" v-bind="e" />
                      </template>
                      {{ rowNumOffset + item.index + 1 }}
                    </div>
                  </div>
                  <div
                    v-for="item in virtualRows"
                    :key="item.index"
                    role="row"
                    class="absolute top-0 left-0 flex w-full border-b"
                    :class="[rowStateClass(item.index), rowInSelection(item.index) ? 'z-10' : '']"
                    :style="{
                      height: `${item.size}px`,
                      transform: `translateY(${item.start}px)`,
                    }"
                  >
                    <div
                      aria-hidden="true"
                      class="flex-none"
                      :style="{ width: `${padLeft + ROW_NUM_WIDTH}px` }"
                    />
                    <div
                      v-for="col in virtualColumns"
                      :key="col.index"
                      role="cell"
                      data-cell
                      :data-row="item.index"
                      :data-col="col.index"
                      class="relative box-border flex-none px-2 font-mono text-xs leading-7"
                      :class="[
                        editable ? 'cursor-text' : 'cursor-pointer',
                        cellHighlightClass(item.index, col.index),
                        isPlaceholderValue(cellValue(item.index, col.index)) ? 'text-muted-foreground italic' : '',
                      ]"
                      :style="{ width: `${col.size}px` }"
                      :title="isEditing(item.index, col.index) ? undefined : cellText(cellValue(item.index, col.index))"
                      @pointerdown="onCellPointerDown($event, item.index, col.index)"
                      @dblclick="onCellDoubleClick(item.index, col.index)"
                    >
                      <template v-if="isRowsMode()">
                        <template v-for="e in [selectionEdges(item.index, col.index)]" :key="0">
                          <SelectionBorder v-if="e" v-bind="e" />
                        </template>
                      </template>
                      <SelectionBorder
                        v-else
                        :row="item.index"
                        :col="col.index"
                        :selected-keys="selection.selectedKeys.value"
                      />
                      <input
                        v-if="isEditing(item.index, col.index)"
                        v-model="editInput"
                        autocapitalize="none"
                        autocorrect="off"
                        autocomplete="off"
                        spellcheck="false"
                        class="h-full w-full truncate bg-transparent px-0 font-mono text-xs not-italic outline-none select-text"
                        @keydown.enter.prevent="commitEdit"
                        @keydown.escape.prevent="cancelEdit"
                        @blur="commitEdit"
                      >
                      <span v-else class="block truncate select-none">
                        {{ cellText(cellValue(item.index, col.index)) }}
                      </span>
                    </div>
                    <div
                      v-if="padRight"
                      aria-hidden="true"
                      class="flex-none"
                      :style="{ width: `${padRight}px` }"
                    />
                  </div>
                </div>
              </div>
            </ContextMenuTrigger>
          </div>
          <ContextMenuContent>
            <template v-if="contextTarget?.type === 'column'">
              <template v-if="sortable">
                <ContextMenuItem @select="setSort(columns[contextTarget.col]?.name ?? '', 'asc')">
                  {{ t('results.sortAsc') }}
                </ContextMenuItem>
                <ContextMenuItem @select="setSort(columns[contextTarget.col]?.name ?? '', 'desc')">
                  {{ t('results.sortDesc') }}
                </ContextMenuItem>
                <ContextMenuItem
                  :disabled="!currentSortDir(columns[contextTarget.col]?.name ?? '')"
                  @select="setSort(columns[contextTarget.col]?.name ?? '', '')"
                >
                  {{ t('results.sortOff') }}
                </ContextMenuItem>
                <ContextMenuSeparator />
              </template>
              <ContextMenuItem @select="copySelection(false)">
                {{ t('common.copy') }}
              </ContextMenuItem>
              <ContextMenuItem @select="copySelection(true)">
                {{ t('results.copyJson') }}
              </ContextMenuItem>
              <ContextMenuSeparator />
              <ContextMenuItem :disabled="!selectionEditable()" @select="setNullSelection">
                {{ t('results.setNull') }}
              </ContextMenuItem>
            </template>
            <template v-else-if="contextTarget?.type === 'row'">
              <ContextMenuItem @select="copySelection(false)">
                {{ t('results.copyRows', { count: countNoun(selectedRowCount, 'common.rowOne', 'common.rowMany') }) }}
              </ContextMenuItem>
              <ContextMenuItem @select="copySelection(true)">
                {{ t('results.copyJson') }}
              </ContextMenuItem>
              <ContextMenuItem :disabled="!editable" @select="cloneContextRows">
                {{ t('results.cloneRows', { count: countNoun(selectedRowCount, 'common.rowOne', 'common.rowMany') }) }}
              </ContextMenuItem>
              <ContextMenuItem
                v-if="selectedRowDeleteState() !== 'all-deleted'"
                variant="destructive"
                :disabled="!editable"
                @select="deleteSelectedLiveRows"
              >
                {{ t('results.deleteRows', { count: countNoun(selectedRowCount, 'common.rowOne', 'common.rowMany') }) }}
              </ContextMenuItem>
              <ContextMenuItem
                v-if="selectedRowDeleteState() !== 'all-live'"
                :disabled="!editable"
                @select="restoreSelectedDeletedRows"
              >
                {{ t('results.restoreRows', { count: countNoun(selectedRowCount, 'common.rowOne', 'common.rowMany') }) }}
              </ContextMenuItem>
              <ContextMenuSeparator />
              <ContextMenuItem :disabled="!selectionEditable()" @select="setNullSelection">
                {{ t('results.setNull') }}
              </ContextMenuItem>
            </template>
            <template v-else-if="contextTarget?.type === 'cell'">
              <template v-for="item in cellMenuItems" :key="item.id">
                <ContextMenuSeparator v-if="item.separatorBefore" />
                <ContextMenuItem :disabled="item.disabled" @select="item.action()">
                  {{ item.label }}
                </ContextMenuItem>
              </template>
            </template>
          </ContextMenuContent>
        </ContextMenu>
            </div>
          </ResizablePanel>
          <template v-if="inspector">
            <ResizableHandle />
            <ResizablePanel :default-size="38" :min-size="28" class="min-w-0">
              <ValueInspectorPanel
                :payload="inspector"
                @close="closeInspector"
                @update:text="onInspectorText"
                @cancel="onInspectorCancel"
                @open-window="openInspectorWindow"
              />
            </ResizablePanel>
          </template>
        </ResizablePanelGroup>
        <Dialog :open="setValueOpen" @update:open="setValueOpen = $event">
          <DialogContent>
            <DialogHeader>
              <DialogTitle>
                {{ t('results.setValueFor', { count: countNoun(selectedCellCount, 'common.cellOne', 'common.cellMany') }) }}
              </DialogTitle>
            </DialogHeader>
            <Input
              v-model="setValueInput"
              autofocus
              @keydown.enter.prevent="setValueSelection"
            />
            <DialogFooter>
              <Button variant="outline" @click="setValueOpen = false">{{ t('common.cancel') }}</Button>
              <Button @click="setValueSelection">{{ t('common.confirm') }}</Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
      </div>
    </template>
  </div>
</template>
