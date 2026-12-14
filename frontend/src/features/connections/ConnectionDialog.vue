<script setup lang="ts">
import { computed, reactive, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { toast } from "@/lib/toast";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import DynamicField from "@/features/connections/DynamicField.vue";
import SshTunnelFields from "@/features/connections/SshTunnelFields.vue";
import { copySshParams } from "@/features/connections/ssh";
import { errorMessage } from "@/lib/errors";
import { CONNECTION_COLORS, connBg, connColor } from "@/lib/colors";
import { asRecord } from "@/lib/utils";
import type { Field, Profile, SaveProfileInput } from "@/lib/wails";
import { useConnectionsStore } from "@/stores/connections";

const props = defineProps<{
  open: boolean;
  profile?: Profile | null;
}>();

const emit = defineEmits<{
  "update:open": [value: boolean];
}>();

const connections = useConnectionsStore();
const { t } = useI18n();
const name = ref("");
const driverId = ref("");
const color = ref("blue");
const params = reactive<Record<string, string>>({});
const saving = ref(false);
const testing = ref(false);

const spec = computed(() => connections.specFor(driverId.value));
const isEdit = computed(() => Boolean(props.profile?.id));

type FieldRow = { id: string; fields: Field[] };

const fieldRows = computed((): FieldRow[] => {
  const rows: FieldRow[] = [];
  const groupIndex = new Map<string, number>();
  for (const field of spec.value) {
    const group = field.group;
    if (!group) {
      rows.push({ id: field.key, fields: [field] });
      continue;
    }
    const existing = groupIndex.get(group);
    if (existing === undefined) {
      groupIndex.set(group, rows.length);
      rows.push({ id: group, fields: [field] });
    } else {
      rows[existing].fields.push(field);
    }
  }
  return rows;
});

function fieldDefault(forDriverId: string, key: string): string {
  return connections.specFor(forDriverId).find((field) => field.key === key)?.default ?? "";
}

function applyDriver(nextDriverId: string, existing?: Record<string, string>) {
  driverId.value = nextDriverId;
  const nextSpec = connections.specFor(nextDriverId);
  const keys = new Set(nextSpec.map((field) => field.key));
  const ssh = copySshParams(existing ?? params);
  for (const key of Object.keys(params)) {
    if (!keys.has(key)) {
      delete params[key];
    }
  }
  for (const field of nextSpec) {
    if (field.secret) {
      params[field.key] = "";
      continue;
    }
    params[field.key] = existing?.[field.key] ?? field.default ?? "";
  }
  Object.assign(params, ssh);
}

watch(
  () => [props.open, props.profile] as const,
  () => {
    if (!props.open) {
      return;
    }
    const fallbackDriver = connections.drivers[0]?.id ?? "";
    name.value = props.profile?.name ?? "";
    color.value = connColor(props.profile?.color);
    applyDriver(props.profile?.driverId || fallbackDriver, asRecord(props.profile?.params ?? null));
  },
  { immediate: true },
);

function onDriverChange(value: unknown) {
  const nextDriverId = String(value ?? "");
  const prevDriverId = driverId.value;
  const prevPortDefault = fieldDefault(prevDriverId, "port");
  const currentPort = params.port ?? "";
  const nextExisting = { ...params };
  // Keep a custom port across driver switches; refresh when still empty/previous default.
  if (!currentPort || currentPort === prevPortDefault) {
    delete nextExisting.port;
  }
  applyDriver(nextDriverId, nextExisting);
}

function payload(): SaveProfileInput {
  return {
    id: props.profile?.id ?? "",
    name: name.value.trim(),
    driverId: driverId.value,
    params: { ...params },
    color: connColor(color.value),
  };
}

async function onTest() {
  testing.value = true;
  try {
    await connections.test(payload());
    toast.success(t("connections.succeeded"));
  } catch (err) {
    toast.error(errorMessage(err), { copy: true });
  } finally {
    testing.value = false;
  }
}

async function onSave() {
  saving.value = true;
  try {
    await connections.save(payload());
    toast.success(isEdit.value ? t("connections.saved") : t("connections.created"));
    emit("update:open", false);
  } catch (err) {
    toast.error(errorMessage(err), { copy: true });
  } finally {
    saving.value = false;
  }
}

async function fetchDatabases() {
  return connections.fetchDatabases(payload());
}
</script>

<template>
  <Dialog :open="open" @update:open="emit('update:open', $event)">
    <DialogContent v-if="open" class="max-h-[min(90vh,40rem)] overflow-y-auto sm:max-w-md">
      <DialogHeader>
        <DialogTitle>{{ isEdit ? t('connections.edit') : t('connections.new') }}</DialogTitle>
      </DialogHeader>

      <form class="grid gap-3" @submit.prevent="onSave">
        <div class="grid gap-1.5">
          <Label for="connection-name">{{ t('common.name') }}</Label>
          <Input id="connection-name" v-model="name" :placeholder="t('connections.namePlaceholder')" required />
        </div>

        <div class="grid gap-1.5">
          <Label>{{ t('common.color') }}</Label>
          <div class="flex flex-wrap gap-1.5">
            <button
              v-for="swatch in CONNECTION_COLORS"
              :key="swatch"
              type="button"
              class="size-6 rounded-full ring-offset-background focus-visible:ring-2 focus-visible:outline-none"
              :class="[connBg(swatch), color === swatch ? 'ring-2 ring-foreground' : 'opacity-80 hover:opacity-100']"
              :title="swatch"
              @click="color = swatch"
            >
              <span class="sr-only">{{ swatch }}</span>
            </button>
          </div>
        </div>

        <div class="grid gap-1.5">
          <Label for="connection-driver">{{ t('common.driver') }}</Label>
          <Select :model-value="driverId" @update:model-value="onDriverChange">
            <SelectTrigger id="connection-driver" class="w-full">
              <SelectValue :placeholder="t('connections.selectDriver')" />
            </SelectTrigger>
            <SelectContent>
              <SelectItem v-for="driver in connections.drivers" :key="driver.id" :value="driver.id">
                {{ driver.displayName }}
              </SelectItem>
            </SelectContent>
          </Select>
        </div>

        <div
          v-for="row in fieldRows"
          :key="row.id"
          :class="row.fields.length > 1 ? 'grid grid-cols-2 gap-2' : undefined"
        >
          <DynamicField
            v-for="field in row.fields"
            :key="`${driverId}:${field.key}`"
            :field="field"
            :model-value="params[field.key] ?? ''"
            :fetch-options="field.fetchable ? fetchDatabases : undefined"
            @update:model-value="params[field.key] = $event"
          />
        </div>

        <SshTunnelFields :params="params" :is-edit="isEdit" />

        <DialogFooter class="mt-2">
          <Button type="button" variant="outline" :disabled="testing || saving" @click="onTest">
            {{ testing ? t('common.testing') : t('common.test') }}
          </Button>
          <Button type="submit" :disabled="saving || testing">
            {{ saving ? t('common.saving') : t('common.save') }}
          </Button>
        </DialogFooter>
      </form>
    </DialogContent>
  </Dialog>
</template>
