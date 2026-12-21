<script setup lang="ts">
import {
  AppWindow,
  ArrowUpDown,
  Database,
  Download,
  Eye,
  FileCode2,
  Keyboard,
  Plus,
  RotateCw,
  Search,
  Settings,
  Table2,
  Unplug,
  Upload,
  X,
} from "@lucide/vue";
import { useEventListener } from "@vueuse/core";
import {
  ListboxContent,
  ListboxFilter,
  ListboxGroup,
  ListboxGroupLabel,
  ListboxItem,
  ListboxRoot,
} from "reka-ui";
import { computed, nextTick, ref, shallowRef, watch, type Component } from "vue";
import { useI18n } from "vue-i18n";
import { useRouter } from "vue-router";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
import { Kbd } from "@/components/ui/kbd";
import { useConnectionDialog } from "@/composables/useConnectionDialog";
import { useExportData } from "@/composables/useExportData";
import { useImportData } from "@/composables/useImportData";
import { usePointerResize } from "@/composables/usePointerResize";
import { useProfileActions } from "@/composables/useProfileActions";
import ConnectionDialog from "@/features/connections/ConnectionDialog.vue";
import { tabCatalog } from "@/features/editor/sql/catalogCache";
import { matchParts, rank } from "@/features/search/match";
import { connBg, connText } from "@/lib/colors";
import { createDoubleShift } from "@/lib/doubleShift";
import { errorMessage, isCanceled } from "@/lib/errors";
import { readJson, writeJson } from "@/lib/persist";
import type { ShortcutId } from "@/lib/shortcuts";
import type { Profile, TableInfo } from "@/lib/wails";
import { useConnectionsStore } from "@/stores/connections";
import { tableDatabase, useExplorerStore } from "@/stores/explorer";
import { isTableTab, useQueryStore, type WorkspaceTab } from "@/stores/query";
import { useSettingsStore } from "@/stores/settings";

const props = defineProps<{ runShortcut: (id: ShortcutId) => void }>();

const SCOPES = ["all", "tables", "connections", "tabs", "actions"] as const;
type Scope = (typeof SCOPES)[number];

type Item = {
  key: string;
  icon: Component;
  iconClass?: string;
  title: string;
  detail?: string;
  /** Connection the item belongs to, shown with its color. */
  profile?: Profile;
  meta?: string;
  offline?: boolean;
  shortcut?: string;
  run: () => void;
};
type Group = { key: string; label: string; items: Item[] };
type Hit = { profileId: string; database: string; table: TableInfo };

const GROUP_LIMIT = 8;
const LIST_LIMIT = 100;

const { t } = useI18n();
const router = useRouter();
const connections = useConnectionsStore();
const explorer = useExplorerStore();
const queries = useQueryStore();
const settings = useSettingsStore();
const { activateProfile, connect } = useProfileActions();
const { openExportData } = useExportData();
const { openImportData } = useImportData();
const { dialogOpen, editing, openCreate } = useConnectionDialog();

const open = ref(false);
const scope = ref<Scope>("all");
const query = ref("");
const listbox = ref<{
  highlightedElement: HTMLElement | null;
  highlightFirstItem: () => void;
  highlightItem: (value: string) => void;
  getItems: () => { ref: HTMLElement; value?: string }[];
}>();

const doubleShift = createDoubleShift();

function onKey(event: KeyboardEvent) {
  // Never stack on another dialog, and do nothing when already open.
  if (doubleShift.onKey(event) && !document.querySelector('[role="dialog"], [role="alertdialog"]')) {
    scope.value = "all";
    query.value = "";
    open.value = true;
  }
}

// Capture: the SQL editor may stop key events from bubbling.
useEventListener(window, ["keydown", "keyup"], onKey, { capture: true });
useEventListener(window, ["pointerdown", "blur"], doubleShift.reset, { capture: true });

const q = computed(() => query.value.trim());

// --- Tables

const hits = shallowRef<Hit[]>([]);
const failures = shallowRef<string[]>([]);
const searching = ref(false);

// Same cached table lists as SQL completion. Loading them opens a closed
// connection, so only connected profiles are asked.
const loadKey = computed(() =>
  open.value && (scope.value === "tables" || (scope.value === "all" && q.value))
    ? connections.connectedIds.join()
    : "",
);

watch(loadKey, async (key) => {
  failures.value = [];
  hits.value = [];
  searching.value = Boolean(key);
  if (!key) {
    return;
  }
  await Promise.all(
    connections.connectedIds.map(async (profileId) => {
      const database = () =>
        explorer.slices[profileId]?.activeDatabase || connections.profileById(profileId)?.params?.database || "";
      try {
        const list = await tabCatalog(profileId, database, () => connections.isConnected(profileId)).tables();
        if (key === loadKey.value) {
          hits.value = [
            ...hits.value,
            ...list.map((table) => ({ profileId, database: tableDatabase(table, database()), table })),
          ];
        }
      } catch (err) {
        if (key !== loadKey.value || isCanceled(err)) {
          return;
        }
        const name = connections.profileById(profileId)?.name ?? profileId;
        failures.value = [...failures.value, t("search.failed", { name, error: errorMessage(err) })];
      }
    }),
  );
  if (key === loadKey.value) {
    searching.value = false;
  }
});

const tables = computed(() => {
  const loaded = connections.connectedIds.flatMap((profileId) =>
    Object.entries(explorer.slices[profileId]?.tablesByDb ?? {}).flatMap(([db, list]) =>
      list.map((table): Hit => ({ profileId, database: tableDatabase(table, db), table })),
    ),
  );
  const unique = new Map<string, Hit>();
  for (const hit of [...loaded, ...hits.value]) {
    const key = [hit.profileId, hit.database, hit.table.schema, hit.table.name].join("\0");
    if (connections.isConnected(hit.profileId) && !unique.has(key)) {
      unique.set(key, hit);
    }
  }
  return rank([...unique], q.value, ([, hit]) => hit.table.name);
});

function tableItem([key, { profileId, database, table }]: [string, Hit]): Item {
  return {
    key: `table:${key}`,
    icon: table.type === "view" ? Eye : Table2,
    title: table.name,
    detail: table.schema && table.schema !== database ? `${database}.${table.schema}` : database,
    profile: connections.profileById(profileId),
    run: () => {
      connections.select(profileId);
      queries.openTable({ profileId, database, schema: table.schema, name: table.name });
      void router.push("/query");
    },
  };
}

// --- Connections, tabs, actions

function connectionItem(profile: Profile): Item {
  const connected = connections.isConnected(profile.id);
  return {
    key: `connection:${profile.id}`,
    icon: Database,
    iconClass: connText(profile.color),
    title: profile.name,
    detail: connections.driverById(profile.driverId)?.displayName,
    meta: connected ? t("connections.connected") : undefined,
    offline: !connected,
    run: () => {
      if (connected) {
        activateProfile(profile);
      } else {
        void connect(profile, { openFirst: true, cancelIfConnecting: false });
      }
    },
  };
}

function tabItem(tab: WorkspaceTab): Item {
  return {
    key: `tab:${tab.id}`,
    icon: isTableTab(tab) ? Table2 : FileCode2,
    title: tab.title,
    detail: isTableTab(tab) ? tab.database : t("nav.query"),
    profile: connections.profileById(tab.profileId),
    offline: !connections.isConnected(tab.profileId),
    run: () => {
      connections.select(tab.profileId);
      queries.selectTab(tab.id);
      void router.push("/query");
    },
  };
}

/** Last used first; tabs not visited in this session follow in tab bar order. */
const tabs = computed(() => {
  const order = new Map(queries.recentTabIds.map((id, index) => [id, index]));
  const at = (tab: WorkspaceTab) => order.get(tab.id) ?? order.size;
  return [...queries.tabs].sort((a, b) => at(a) - at(b));
});

/** Tabs of disconnected databases go last; the order is otherwise kept. */
function offlineLast(list: WorkspaceTab[]): WorkspaceTab[] {
  const online = (tab: WorkspaceTab) => connections.isConnected(tab.profileId);
  return [...list.filter(online), ...list.filter((tab) => !online(tab))];
}

const actions = computed<Item[]>(() => {
  const tab = queries.activeTab;
  const list: Item[] = [];
  const shortcut = (id: ShortcutId, icon: Component, title: string, key: string, detail?: string) =>
    list.push({ key: id, icon, title, detail, shortcut: key, run: () => props.runShortcut(id) });
  const go = (path: string, icon: Component, title: string, detail?: string) =>
    list.push({ key: path, icon, title, detail, run: () => void router.push(path) });

  if (connections.selected) {
    shortcut("tab.new", FileCode2, t("shortcuts.newQueryTab"), "T");
    shortcut("window.new", AppWindow, t("shortcuts.newWindow"), "N");
  }
  if (tab) {
    shortcut("tab.close", X, t("shortcuts.closeTab"), "W", tab.title);
  }
  if (isTableTab(tab)) {
    shortcut("tab.reload", RotateCw, t("shortcuts.reloadTable"), "R", tab.title);
  }
  list.push(
    { key: "connection.new", icon: Plus, title: t("connections.new"), run: openCreate },
    { key: "import", icon: Upload, title: t("common.import"), run: () => openImportData() },
    { key: "export", icon: Download, title: t("common.export"), run: () => openExportData() },
  );
  go("/transfers", ArrowUpDown, t("nav.transfers"));
  go("/settings", Settings, t("settings.title"));
  go("/settings/shortcuts", Keyboard, t("shortcuts.title"), t("settings.title"));
  return list;
});

// --- List

const groups = computed<Group[]>(() => {
  const title = (item: { title: string }) => item.title;
  const all = scope.value === "all";
  const limit = all ? GROUP_LIMIT : LIST_LIMIT;
  const out: Group[] = [];
  const add = (key: Scope | "recent", label: string, items: Item[]) => {
    if (items.length > 0) {
      out.push({ key, label, items });
    }
  };

  if (all && !q.value) {
    add("recent", t("connections.recent"), [
      ...offlineLast(tabs.value.filter((tab) => tab.id !== queries.activeTabId)).slice(0, 4).map(tabItem),
      ...connections.recentProfiles.filter((p) => p.id !== connections.selectedId).slice(0, 2).map(connectionItem),
    ]);
    add("actions", t("common.actions"), actions.value);
    return out;
  }
  if (all || scope.value === "tables") {
    add("tables", t("export.tables"), tables.value.slice(0, limit).map(tableItem));
  }
  if (all || scope.value === "connections") {
    const found = rank(connections.profiles, q.value, (p) => p.name);
    add("connections", t("nav.connections"), found.slice(0, limit).map(connectionItem));
  }
  if (all || scope.value === "tabs") {
    add("tabs", t("search.openTabs"), offlineLast(rank(tabs.value, q.value, title)).slice(0, limit).map(tabItem));
  }
  if (all || scope.value === "actions") {
    add("actions", t("common.actions"), rank(actions.value, q.value, title));
  }
  return out;
});

const scopeLabels = computed<Record<Scope, string>>(() => ({
  all: t("search.all"),
  tables: t("export.tables"),
  connections: t("nav.connections"),
  tabs: t("search.openTabs"),
  actions: t("common.actions"),
}));

const placeholder = computed(
  () =>
    ({
      all: t("search.placeholderAll"),
      tables: t("search.placeholderTables"),
      connections: t("search.placeholderConnections"),
      tabs: t("search.placeholderTabs"),
      actions: t("search.placeholderActions"),
    })[scope.value],
);

// The first row stays selected while results arrive, until the user moves.
const moved = ref(false);

watch([scope, q], () => {
  moved.value = false;
});

watch(
  () => groups.value.map((group) => group.items.map((item) => item.key).join()).join(),
  () => {
    if (!moved.value) {
      listbox.value?.highlightFirstItem();
    }
  },
  { flush: "post" },
);

function cycleScope(event: KeyboardEvent) {
  const step = event.shiftKey ? SCOPES.length - 1 : 1;
  scope.value = SCOPES[(SCOPES.indexOf(scope.value) + step) % SCOPES.length]!;
}

/** Up on the first row goes to the last one. Runs before the listbox handles the key. */
function wrapUp(event: KeyboardEvent) {
  const items = listbox.value?.getItems() ?? [];
  const last = items.at(-1)?.value;
  if (event.isComposing || !last || listbox.value?.highlightedElement !== items[0]?.ref) {
    return;
  }
  event.preventDefault();
  event.stopPropagation();
  moved.value = true;
  listbox.value?.highlightItem(last);
}

// --- Size

type Size = { width: number; height: number };

const SIZE_KEY = "lotustab.searchSize";
const MIN_SIZE: Size = { width: 420, height: 260 };
/** x: how the width follows the pointer; y: whether the height does. */
const HANDLES = [
  { x: -1, y: 0, cursor: "ew-resize", class: "inset-y-0 left-0 w-1.5" },
  { x: 1, y: 0, cursor: "ew-resize", class: "inset-y-0 right-0 w-1.5" },
  { x: 0, y: 1, cursor: "ns-resize", class: "inset-x-0 bottom-0 h-1.5" },
  { x: -1, y: 1, cursor: "nesw-resize", class: "bottom-0 left-0 size-3.5" },
  { x: 1, y: 1, cursor: "nwse-resize", class: "right-0 bottom-0 size-3.5" },
];

function storedSize(): Size | null {
  const value = readJson<Partial<Size> | null>(SIZE_KEY, null);
  return typeof value?.width === "number" && typeof value.height === "number"
    ? { width: value.width, height: value.height }
    : null;
}

/** Null until the user resizes: the height then follows the results. */
const size = ref<Size | null>(storedSize());

const { start: startResize } = usePointerResize<{ from: Size; handle: (typeof HANDLES)[number] }>({
  onMove(event, { startX, startY, from, handle }) {
    size.value = {
      // The panel is centered, so each side takes half of the change.
      width: Math.max(MIN_SIZE.width, from.width + (event.clientX - startX) * handle.x * 2),
      height: Math.max(MIN_SIZE.height, from.height + (event.clientY - startY) * handle.y),
    };
  },
  onEnd: () => writeJson(SIZE_KEY, size.value),
});

function onResizeStart(event: PointerEvent, handle: (typeof HANDLES)[number]) {
  const panel = (event.currentTarget as HTMLElement).closest<HTMLElement>('[role="dialog"]');
  if (event.button !== 0 || !panel) {
    return;
  }
  // The shown size: CSS may cap the stored one to the window.
  startResize(event, { from: { width: panel.offsetWidth, height: panel.offsetHeight }, handle }, handle.cursor);
}

async function select(item: Item) {
  open.value = false;
  // Let the dialog release focus before the action opens something else.
  await nextTick();
  item.run();
}
</script>

<template>
  <!-- Not modal: no backdrop, the workspace behind stays visible and clickable. -->
  <Dialog v-model:open="open" :modal="false">
    <DialogContent
      :show-close-button="false"
      :aria-describedby="undefined"
      class="top-[12vh] flex max-h-[calc(88vh-1rem)] w-[680px] translate-y-0 flex-col gap-0 overflow-hidden p-0 shadow-2xl sm:max-w-[calc(100%-2rem)]"
      :style="size ? { width: `${size.width}px`, height: `${size.height}px` } : undefined"
      @open-auto-focus.prevent
    >
      <DialogTitle class="sr-only">{{ t('search.title') }}</DialogTitle>
      <ListboxRoot
        ref="listbox"
        highlight-on-hover
        class="flex min-h-0 min-w-0 flex-1 flex-col"
        @leave="listbox?.highlightFirstItem()"
      >
        <div class="flex shrink-0 gap-0.5 overflow-x-auto p-2">
          <button
            v-for="id in SCOPES"
            :key="id"
            type="button"
            tabindex="-1"
            :aria-pressed="scope === id"
            class="h-7 shrink-0 rounded-md px-2.5 text-[13px] font-medium"
            :class="scope === id ? 'bg-accent text-accent-foreground' : 'text-muted-foreground hover:text-foreground'"
            @mousedown.prevent
            @click="scope = id"
          >
            {{ scopeLabels[id] }}
          </button>
        </div>

        <div class="flex h-12 shrink-0 items-center gap-2.5 border-y px-4.5" @keydown.up.capture="wrapUp">
          <Search class="text-muted-foreground size-4 shrink-0" />
          <ListboxFilter
            v-model="query"
            auto-focus
            :placeholder="placeholder"
            :aria-label="t('search.title')"
            autocomplete="off"
            autocapitalize="off"
            spellcheck="false"
            class="placeholder:text-muted-foreground h-full min-w-0 flex-1 bg-transparent text-base outline-none"
            @keydown.tab.prevent="cycleScope"
            @keydown.up="moved = true"
            @keydown.down="moved = true"
          />
          <Kbd>Esc</Kbd>
        </div>

        <ListboxContent
          class="min-h-0 flex-1 overflow-y-auto p-2"
          :class="size ? '' : 'max-h-[min(26rem,60vh)]'"
          @pointermove="moved = true"
        >
          <ListboxGroup v-for="group in groups" :key="group.key" class="not-first:mt-1.5">
            <ListboxGroupLabel
              class="text-muted-foreground flex h-7 items-center px-2.5 text-xs font-medium"
              :class="scope === 'all' ? '' : 'sr-only'"
            >
              {{ group.label }}
            </ListboxGroupLabel>
            <ListboxItem
              v-for="item in group.items"
              :key="item.key"
              :value="item.key"
              class="data-highlighted:bg-accent flex h-9 cursor-default items-center gap-2.5 rounded-md px-2.5 outline-none select-none"
              @select.prevent="select(item)"
            >
              <component :is="item.icon" class="size-4 shrink-0" :class="item.iconClass ?? 'text-muted-foreground'" />
              <span class="max-w-[60%] shrink-0 truncate text-sm">
                <template v-for="(part, index) in matchParts(item.title, q)" :key="index">
                  <span v-if="part.match" class="font-semibold text-blue-600 dark:text-blue-400">{{ part.text }}</span>
                  <template v-else>{{ part.text }}</template>
                </template>
              </span>
              <span class="text-muted-foreground min-w-0 flex-1 truncate text-xs">{{ item.detail }}</span>
              <span v-if="item.profile" class="text-muted-foreground flex max-w-[35%] items-center gap-1.5 text-xs">
                <span class="size-2 shrink-0 rounded-full" :class="connBg(item.profile.color)" />
                <span class="truncate">{{ item.profile.name }}</span>
              </span>
              <span v-if="item.meta" class="text-muted-foreground shrink-0 text-xs">{{ item.meta }}</span>
              <span
                v-if="item.offline && settings.markOfflineInSearch"
                class="text-muted-foreground shrink-0 opacity-50"
                :title="t('connections.offline')"
              >
                <Unplug class="size-3.5" />
                <span class="sr-only">{{ t('connections.offline') }}</span>
              </span>
              <Kbd v-if="item.shortcut" class="bg-foreground/10">⌘/Ctrl+{{ item.shortcut }}</Kbd>
            </ListboxItem>
          </ListboxGroup>

          <p v-if="searching" class="text-muted-foreground px-2.5 py-2 text-xs">{{ t('common.searching') }}</p>
          <div v-else-if="groups.length === 0 && q" class="px-2.5 py-10 text-center">
            <p class="text-sm font-medium break-words">{{ t('search.noMatches', { query: q }) }}</p>
            <p class="text-muted-foreground mt-1 text-xs">{{ t('search.noMatchesHint') }}</p>
          </div>
          <p v-else-if="groups.length === 0 && scope !== 'tables'" class="text-muted-foreground px-2.5 py-2 text-xs">
            {{ t('search.empty') }}
          </p>
          <p
            v-for="failure in failures"
            :key="failure"
            class="text-destructive px-2.5 py-1 text-xs break-words"
          >
            {{ failure }}
          </p>
          <template v-if="scope === 'tables'">
            <p v-if="tables.length > LIST_LIMIT" class="text-muted-foreground px-2.5 py-1 text-xs">
              {{ t('connections.searchLimit', { n: LIST_LIMIT }) }}
            </p>
            <p class="text-muted-foreground px-2.5 py-2 text-xs">{{ t('search.connectedOnly') }}</p>
          </template>
        </ListboxContent>

        <div class="text-muted-foreground flex h-10 shrink-0 items-center gap-1.5 border-t px-4.5 text-xs">
          <Kbd>Tab</Kbd>
          <span class="flex-1">{{ t('search.nextSection') }}</span>
          <template v-if="groups.length > 0">
            <Kbd>↵</Kbd>
            <span>{{ scope === 'actions' ? t('search.run') : t('search.open') }}</span>
          </template>
        </div>
      </ListboxRoot>
      <div
        v-for="handle in HANDLES"
        :key="handle.class"
        aria-hidden="true"
        class="absolute z-10 touch-none"
        :class="handle.class"
        :style="{ cursor: handle.cursor }"
        @mousedown.prevent
        @pointerdown="onResizeStart($event, handle)"
      />
    </DialogContent>
  </Dialog>
  <ConnectionDialog v-model:open="dialogOpen" :profile="editing" />
</template>
