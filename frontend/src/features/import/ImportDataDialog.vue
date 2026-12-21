<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { Events } from "@wailsio/runtime";
import { FileCode, RefreshCw } from "@lucide/vue";
import { toast } from "@/lib/toast";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Switch } from "@/components/ui/switch";
import LotusLoader from "@/components/LotusLoader.vue";
import DatabaseCombobox from "@/components/DatabaseCombobox.vue";
import { formatBytes, formatDuration, formatRows } from "@/features/export/format";
import { sortDatabases } from "@/features/explorer/catalogRows";
import { errorMessage, isCanceled } from "@/lib/errors";
import {
  ConnectionsService,
  ImportService,
  type ImportFile,
  type ImportResult,
} from "@/lib/wails";
import { useConnectionsStore } from "@/stores/connections";
import { useExplorerStore } from "@/stores/explorer";
import { useTransfersStore } from "@/stores/transfers";

const props = defineProps<{
  open: boolean;
  profileId?: string;
  database?: string;
}>();

const emit = defineEmits<{
  "update:open": [value: boolean];
}>();

type Progress = {
  statements: number;
  failed: number;
  bytes: number;
  totalBytes: number;
  statement?: string;
};

type Phase = "form" | "importing" | "done";

/** Combobox value for "no database: the file chooses with USE". */
const FROM_FILE = "__none__";

const { t } = useI18n();
const connections = useConnectionsStore();
const explorer = useExplorerStore();
const transfers = useTransfersStore();
const transferId = ref("");

const profileId = ref("");
const database = ref("");
const databases = ref<string[]>([]);
const loadingDbs = ref(false);
const dbError = ref("");
const file = ref<ImportFile | null>(null);
const browsing = ref(false);
const continueOnError = ref(false);
const replaceTables = ref(false);

const phase = ref<Phase>("form");
const progress = ref<Progress>(emptyProgress());
const result = ref<ImportResult | null>(null);
const pending = ref<{ cancel: () => void } | null>(null);
const startedAt = ref(0);
const elapsedMs = ref(0);
let tick: ReturnType<typeof setInterval> | null = null;

const importableProfiles = computed(() =>
  connections.profiles.filter((p) => connections.canImport(p.id)),
);
const canStart = computed(
  () => phase.value === "form" && Boolean(profileId.value && file.value?.path),
);
const resultSummary = computed(() => (result.value ? summaryOf(result.value) : ""));
const percent = computed(() => {
  const total = progress.value.totalBytes;
  if (total <= 0) {
    return 0;
  }
  return Math.min(100, Math.round((progress.value.bytes / total) * 100));
});
const remainingLabel = computed(() => {
  const { bytes, totalBytes } = progress.value;
  const elapsed = elapsedMs.value;
  if (bytes <= 0 || totalBytes <= 0 || elapsed <= 0) {
    return "";
  }
  const leftMs = ((totalBytes - bytes) / bytes) * elapsed;
  if (!Number.isFinite(leftMs) || leftMs <= 0) {
    return "";
  }
  return t("common.remaining", { duration: formatDuration(leftMs) });
});

function summaryOf(res: ImportResult): string {
  return res.stopped
    ? t("import.stopped", { n: formatRows(res.statements) })
    : t("import.doneWithErrors", { n: formatRows(res.statements), failed: formatRows(res.failed) });
}

function emptyProgress(): Progress {
  return { statements: 0, failed: 0, bytes: 0, totalBytes: 0 };
}

watch(
  () => [props.open, props.profileId, props.database] as const,
  ([open, nextProfile, nextDatabase]) => {
    if (!open || phase.value === "importing") {
      return;
    }
    resetForm(nextProfile ?? "", nextDatabase ?? "");
  },
);

// A connection that drops while the form is open is no longer a valid target.
watch(importableProfiles, (list) => {
  if (phase.value === "form" && profileId.value && !list.some((p) => p.id === profileId.value)) {
    onProfileChange("");
  }
});

Events.On("import:progress", (ev) => {
  if (phase.value !== "importing") {
    return;
  }
  const data = ev.data as Progress | Progress[] | null;
  const next = Array.isArray(data) ? data[0] : data;
  if (!next || typeof next !== "object") {
    return;
  }
  progress.value = {
    statements: Number(next.statements) || 0,
    failed: Number(next.failed) || 0,
    bytes: Number(next.bytes) || 0,
    totalBytes: Number(next.totalBytes) || progress.value.totalBytes,
    statement:
      typeof next.statement === "string" && next.statement
        ? next.statement
        : progress.value.statement,
  };
  if (transferId.value) {
    transfers.update(transferId.value, {
      rows: progress.value.statements,
      bytes: progress.value.bytes,
      failed: progress.value.failed,
    });
  }
});

onUnmounted(() => {
  pending.value?.cancel();
  stopClock();
});

if (import.meta.env.VITE_SHOTS === "1") {
  void import("@/shots/importShot").then(({ bindImportShot }) =>
    bindImportShot({
      ready: () => Boolean(profileId.value) && !loadingDbs.value && databases.value.length > 0,
      setDatabase: (name) => {
        database.value = name;
      },
      setFile: (next) => {
        file.value = next;
      },
      showRunning: (next, elapsed) => {
        progress.value = { ...next };
        elapsedMs.value = elapsed;
        phase.value = "importing";
      },
      showResult: (res) => {
        result.value = res;
        phase.value = "done";
      },
    }),
  );
}

function defaultProfile(preferred: string): string {
  const list = importableProfiles.value;
  if (preferred && list.some((p) => p.id === preferred)) {
    return preferred;
  }
  if (connections.selectedId && list.some((p) => p.id === connections.selectedId)) {
    return connections.selectedId;
  }
  return list.length === 1 ? list[0].id : "";
}

function resetForm(nextProfile: string, nextDatabase: string) {
  phase.value = "form";
  progress.value = emptyProgress();
  result.value = null;
  file.value = null;
  continueOnError.value = false;
  replaceTables.value = false;
  elapsedMs.value = 0;
  profileId.value = defaultProfile(nextProfile);
  database.value = profileId.value === nextProfile ? nextDatabase : "";
  if (!database.value && explorer.profileId === profileId.value) {
    database.value = explorer.activeDatabase;
  }
  databases.value = [];
  dbError.value = "";
  if (profileId.value) {
    void loadDatabases(profileId.value, database.value);
  }
}

function onProfileChange(id: string) {
  profileId.value = id;
  database.value = "";
  databases.value = [];
  dbError.value = "";
  if (id) {
    void loadDatabases(id);
  }
}

async function loadDatabases(id: string, keepDatabase = "") {
  loadingDbs.value = true;
  dbError.value = "";
  try {
    const list = sortDatabases((await ConnectionsService.Databases(id)) ?? []);
    if (profileId.value !== id) {
      return;
    }
    databases.value = list;
    const preferred = keepDatabase || database.value;
    database.value = preferred && list.includes(preferred) ? preferred : "";
  } catch (err) {
    if (isCanceled(err) || profileId.value !== id) {
      return;
    }
    dbError.value = errorMessage(err);
  } finally {
    if (profileId.value === id) {
      loadingDbs.value = false;
    }
  }
}

async function chooseFile() {
  if (browsing.value) {
    return;
  }
  browsing.value = true;
  try {
    const chosen = await ImportService.ChooseFile();
    if (chosen && !chosen.canceled && chosen.path) {
      file.value = chosen;
    }
  } catch (err) {
    toast.error(errorMessage(err), { copy: true });
  } finally {
    browsing.value = false;
  }
}

function startClock() {
  startedAt.value = Date.now();
  elapsedMs.value = 0;
  stopClock();
  tick = setInterval(() => {
    elapsedMs.value = Date.now() - startedAt.value;
  }, 1000);
}

function stopClock() {
  if (tick) {
    clearInterval(tick);
    tick = null;
  }
}

function refreshExplorer(id: string) {
  if (explorer.hasCatalog(id)) {
    void explorer.refresh(id).catch(() => {});
  }
}

async function startImport() {
  if (!canStart.value || !file.value) {
    return;
  }
  const id = profileId.value;
  const fileName = file.value.name;
  progress.value = { ...emptyProgress(), totalBytes: file.value.size };
  result.value = null;
  phase.value = "importing";
  startClock();
  const tid = transfers.start(fileName, null, { kind: "import", totalBytes: file.value.size });
  transferId.value = tid;
  const call = ImportService.ImportSQL({
    profileId: id,
    database: database.value,
    path: file.value.path,
    continueOnError: continueOnError.value,
    replaceTables: replaceTables.value,
  });
  pending.value = call;
  try {
    const res = await call;
    refreshExplorer(id);
    if (!res || res.canceled) {
      transfers.finish(tid, {
        canceled: true,
        rows: res?.statements ?? progress.value.statements,
        bytes: res?.bytes ?? progress.value.bytes,
        failed: res?.failed ?? progress.value.failed,
      });
      if (pending.value === call) {
        toast.info(t("import.canceled", { n: formatRows(res?.statements ?? progress.value.statements) }));
        phase.value = "form";
      }
      return;
    }
    const firstError = res.errors?.[0]?.message;
    if (res.stopped) {
      transfers.update(tid, { rows: res.statements, bytes: res.bytes, failed: res.failed });
      transfers.fail(tid, firstError ?? summaryOf(res));
    } else {
      transfers.finish(tid, {
        rows: res.statements,
        bytes: res.bytes,
        failed: res.failed,
        error: res.failed > 0 ? firstError : undefined,
      });
    }
    if (pending.value !== call) {
      return;
    }
    if (res.failed === 0 && !res.stopped) {
      toast.success(t("import.done", { n: formatRows(res.statements), file: fileName }));
      phase.value = "form";
      emit("update:open", false);
      return;
    }
    if (!props.open) {
      toast.warning(summaryOf(res), { description: firstError, copy: true });
      phase.value = "form";
      return;
    }
    // Keep the dialog open so the failed statements can be read.
    result.value = res;
    phase.value = "done";
  } catch (err) {
    if (isCanceled(err)) {
      transfers.finish(tid, {
        canceled: true,
        rows: progress.value.statements,
        bytes: progress.value.bytes,
        failed: progress.value.failed,
      });
    } else {
      transfers.fail(tid, errorMessage(err));
    }
    if (pending.value !== call) {
      return;
    }
    phase.value = "form";
    if (!isCanceled(err)) {
      refreshExplorer(id);
      toast.error(errorMessage(err), { copy: true });
    }
  } finally {
    stopClock();
    if (transferId.value === tid) {
      transferId.value = "";
    }
    if (pending.value === call) {
      pending.value = null;
    }
  }
}

function cancelImport() {
  pending.value?.cancel();
}

function onOpenChange(next: boolean) {
  emit("update:open", next);
}
</script>

<template>
  <Dialog :open="open" @update:open="onOpenChange">
    <DialogContent class="sm:max-w-lg max-h-[90vh] overflow-y-auto" :show-close-button="true">
      <DialogHeader>
        <DialogTitle>{{ t('import.title') }}</DialogTitle>
        <DialogDescription>{{ t('import.help') }}</DialogDescription>
      </DialogHeader>

      <div v-if="phase === 'importing'" class="grid gap-3 py-2">
        <div class="flex items-center gap-2 text-sm">
          <LotusLoader class="size-4" :label="t('import.importing')" />
          <span class="truncate">{{ t('import.importing') }} · {{ file?.name }}</span>
        </div>
        <div class="bg-muted h-2 w-full overflow-hidden rounded-full">
          <div class="bg-primary h-full transition-all" :style="{ width: `${percent}%` }" />
        </div>
        <p class="text-muted-foreground text-sm">
          {{ percent }}%
          · {{ formatBytes(progress.bytes) }} / {{ formatBytes(progress.totalBytes) }}
          · {{ t('import.statements', { n: formatRows(progress.statements) }) }}
          <span v-if="progress.failed" class="text-destructive">
            · {{ t('import.failedCount', { n: formatRows(progress.failed) }) }}
          </span>
        </p>
        <p class="text-muted-foreground text-sm">
          {{ t('common.elapsed', { duration: formatDuration(elapsedMs) }) }}
          <template v-if="remainingLabel"> · {{ remainingLabel }}</template>
        </p>
        <pre
          v-if="progress.statement"
          class="bg-muted text-muted-foreground max-h-32 overflow-auto rounded-md p-2 font-mono text-xs whitespace-pre-wrap break-all"
        >{{ progress.statement }}</pre>
      </div>

      <div v-else-if="phase === 'done' && result" class="grid gap-3 py-2">
        <p class="text-sm">{{ resultSummary }}</p>
        <p v-if="result.failed > (result.errors?.length ?? 0)" class="text-muted-foreground text-xs">
          {{ t('import.errorsTruncated', { n: result.errors?.length ?? 0 }) }}
        </p>
        <div class="grid max-h-72 gap-2 overflow-auto">
          <div
            v-for="item in result.errors ?? []"
            :key="item.index"
            class="border-destructive/40 grid gap-1 rounded-md border p-2"
          >
            <p class="text-destructive text-xs font-medium">
              {{ t('import.statementN', { n: formatRows(item.index) }) }}: {{ item.message }}
            </p>
            <pre
              class="bg-muted text-muted-foreground max-h-24 overflow-auto rounded p-1.5 font-mono text-xs whitespace-pre-wrap break-all"
            >{{ item.statement }}</pre>
          </div>
        </div>
      </div>

      <div v-else class="grid gap-3">
        <div class="grid gap-1.5">
          <Label>{{ t('export.connection') }}</Label>
          <Select
            :model-value="profileId"
            :disabled="importableProfiles.length === 0"
            @update:model-value="(v) => onProfileChange(String(v ?? ''))"
          >
            <SelectTrigger class="w-full">
              <SelectValue :placeholder="t('export.selectConnection')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="profile in importableProfiles" :key="profile.id" :value="profile.id">
                {{ profile.name }}
              </SelectItem>
            </SelectContent>
          </Select>
          <p v-if="importableProfiles.length === 0" class="text-muted-foreground text-xs">
            {{ t('import.noConnections') }}
          </p>
        </div>

        <div class="grid gap-1.5">
          <Label>{{ t('common.database') }}</Label>
          <div class="flex items-center gap-1.5">
            <DatabaseCombobox
              class="h-8 min-w-0 flex-1"
              :model-value="database"
              :options="databases"
              :disabled="!profileId || loadingDbs"
              :none-value="FROM_FILE"
              :none-label="t('import.databaseFromFile')"
              @update:model-value="(v: string) => (database = v === FROM_FILE ? '' : v)"
            />
            <Button
              type="button"
              size="icon-sm"
              variant="outline"
              :disabled="!profileId || loadingDbs"
              :title="t('connections.reloadDatabases')"
              @click="profileId && loadDatabases(profileId, database)"
            >
              <RefreshCw :class="loadingDbs ? 'size-3.5 animate-spin' : 'size-3.5'" />
            </Button>
          </div>
          <p v-if="dbError" class="text-destructive text-xs">{{ dbError }}</p>
          <p v-else class="text-muted-foreground text-xs">{{ t('import.databaseHelp') }}</p>
        </div>

        <div class="grid gap-1.5">
          <Label>{{ t('import.file') }}</Label>
          <div class="flex items-center gap-1.5">
            <div
              class="border-input flex h-8 min-w-0 flex-1 items-center gap-2 rounded-md border px-2.5 text-sm"
              :class="file ? '' : 'text-muted-foreground'"
            >
              <FileCode class="size-3.5 shrink-0" />
              <span class="truncate" :title="file?.path">{{ file?.name ?? t('import.noFile') }}</span>
              <span v-if="file" class="text-muted-foreground ml-auto shrink-0 text-xs">
                {{ formatBytes(file.size) }}
              </span>
            </div>
            <Button type="button" size="sm" variant="outline" :disabled="browsing" @click="chooseFile">
              {{ t('common.browse') }}
            </Button>
          </div>
        </div>

        <div class="flex items-center justify-between gap-4">
          <div class="grid gap-0.5">
            <Label for="import-replace">{{ t('import.replaceTables') }}</Label>
            <p class="text-xs" :class="replaceTables ? 'text-destructive' : 'text-muted-foreground'">
              {{ t('import.replaceTablesHelp') }}
            </p>
          </div>
          <Switch
            id="import-replace"
            :model-value="replaceTables"
            @update:model-value="(v) => (replaceTables = v === true)"
          />
        </div>

        <div class="flex items-center justify-between gap-4">
          <div class="grid gap-0.5">
            <Label for="import-continue">{{ t('import.continueOnError') }}</Label>
            <p class="text-muted-foreground text-xs">{{ t('import.continueOnErrorHelp') }}</p>
          </div>
          <Switch
            id="import-continue"
            :model-value="continueOnError"
            @update:model-value="(v) => (continueOnError = v === true)"
          />
        </div>
      </div>

      <DialogFooter>
        <template v-if="phase === 'importing'">
          <Button type="button" variant="ghost" @click="emit('update:open', false)">
            {{ t('common.close') }}
          </Button>
          <Button type="button" variant="outline" @click="cancelImport">
            {{ t('import.cancel') }}
          </Button>
        </template>
        <template v-else-if="phase === 'done'">
          <Button type="button" variant="outline" @click="phase = 'form'">
            {{ t('import.back') }}
          </Button>
          <Button type="button" @click="emit('update:open', false)">
            {{ t('common.close') }}
          </Button>
        </template>
        <template v-else>
          <Button type="button" variant="outline" @click="emit('update:open', false)">
            {{ t('common.close') }}
          </Button>
          <Button type="button" :disabled="!canStart" @click="startImport">
            {{ t('import.start') }}
          </Button>
        </template>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
