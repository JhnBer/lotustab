<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { useConnectionsStore } from "@/stores/connections";
import { useI18n } from "vue-i18n";
import { GripVertical, Pencil, Pin, Plug, Plus, Search, Trash2, Unplug } from "@lucide/vue";
import { VueDraggable } from "vue-draggable-plus";
import { toast } from "@/lib/toast";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import {
  ContextMenu,
  ContextMenuContent,
  ContextMenuItem,
  ContextMenuSeparator,
  ContextMenuTrigger,
} from "@/components/ui/context-menu";
import { Spinner } from "@/components/ui/spinner";
import {
  Table,
  TableBody,
  TableCell,
  TableEmpty,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import ConnectionDialog from "@/features/connections/ConnectionDialog.vue";
import { filterProfiles } from "@/features/connections/filter";
import { useConnectionDialog } from "@/composables/useConnectionDialog";
import { useExportData } from "@/composables/useExportData";
import { useProfileActions } from "@/composables/useProfileActions";
import { errorMessage } from "@/lib/errors";
import { connBg } from "@/lib/colors";
import { asRecord } from "@/lib/utils";
import type { Profile } from "@/lib/wails";

const connections = useConnectionsStore();
const { t } = useI18n();
const { dialogOpen, editing, openCreate, openEdit } = useConnectionDialog();

onMounted(() => {
  if (import.meta.env.VITE_SHOTS !== "1") {
    return;
  }
  void import("@/shots/connectionEdit").then((mod) => {
    mod.registerConnectionOpener(openEdit);
  });
});
const { openExportData } = useExportData();
const { activateProfile, connect, disconnect, togglePin, clone, remove } = useProfileActions();

const query = ref("");
const filtering = computed(() => query.value.trim() !== "");

// Reordering writes the whole list back, so it is off while the list is filtered.
const sortableProfiles = computed({
  get: () => filterProfiles(connections.profiles, query.value),
  set: (next: Profile[]) => {
    connections.profiles = next;
  },
});

function param(profile: Profile, key: string) {
  return asRecord(profile.params)[key] || "—";
}

function openQuery(profile: Profile) {
  activateProfile(profile, { openTab: true });
}

async function connectAndOpen(profile: Profile) {
  await connect(profile, { openQuery: true });
}

async function onReorder() {
  try {
    await connections.reorderProfiles(sortableProfiles.value.map((p) => p.id));
  } catch (err) {
    toast.error(errorMessage(err), { copy: true });
  }
}
</script>

<template>
  <div class="flex h-full min-h-0 flex-col gap-4">
    <div class="flex items-center justify-between gap-2">
      <div>
        <h1 class="text-lg font-semibold tracking-tight">{{ t('connections.title') }}</h1>
        <p class="text-muted-foreground text-sm">
          {{ t('connections.subtitle') }}
        </p>
      </div>
      <Button size="sm" @click="openCreate">
        <Plus class="size-3.5" />
        {{ t('connections.new') }}
      </Button>
    </div>

    <div v-if="connections.profiles.length > 0" class="relative max-w-64">
      <Search class="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2" />
      <Input
        v-model="query"
        class="pl-8"
        :placeholder="t('connections.search')"
        :aria-label="t('connections.search')"
        @keydown.esc="query = ''"
      />
    </div>

    <div class="min-h-0 flex-1 overflow-auto border">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead class="w-8" />
            <TableHead>{{ t('common.name') }}</TableHead>
            <TableHead>{{ t('common.driver') }}</TableHead>
            <TableHead>{{ t('common.host') }}</TableHead>
            <TableHead>{{ t('common.port') }}</TableHead>
            <TableHead>{{ t('common.database') }}</TableHead>
            <TableHead>{{ t('common.status') }}</TableHead>
            <TableHead class="text-right">{{ t('common.actions') }}</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody v-if="connections.profiles.length === 0">
          <TableEmpty :colspan="8">
            <div class="text-muted-foreground flex flex-col items-center gap-2">
              <span>{{ t('connections.empty') }}</span>
              <Button size="sm" variant="outline" @click="openCreate">
                {{ t('connections.emptyHint') }}
              </Button>
            </div>
          </TableEmpty>
        </TableBody>
        <TableBody v-else-if="sortableProfiles.length === 0">
          <TableEmpty :colspan="8">
            <span class="text-muted-foreground">{{ t('connections.noMatchingConnections') }}</span>
          </TableEmpty>
        </TableBody>
        <VueDraggable
          v-else
          v-model="sortableProfiles"
          tag="tbody"
          :animation="150"
          :disabled="filtering"
          handle=".drag-handle"
          :force-fallback="true"
          class="[&_tr:last-child]:border-0"
          @end="onReorder"
        >
          <ContextMenu v-for="profile in sortableProfiles" :key="profile.id">
            <ContextMenuTrigger as-child>
              <TableRow>
                <TableCell class="w-8 px-1">
                  <button
                    type="button"
                    class="drag-handle text-muted-foreground hover:text-foreground flex cursor-grab items-center justify-center active:cursor-grabbing"
                    :class="filtering && 'pointer-events-none opacity-30'"
                    :title="t('connections.reorder')"
                    @click.stop
                  >
                    <GripVertical class="size-3.5" />
                    <span class="sr-only">{{ t('connections.reorder') }}</span>
                  </button>
                </TableCell>
                <TableCell>
                  <button
                    type="button"
                    class="flex items-center gap-2 font-medium hover:underline"
                    @click="openQuery(profile)"
                  >
                    <span class="size-2.5 shrink-0 rounded-full" :class="connBg(profile.color)" />
                    {{ profile.name }}
                  </button>
                </TableCell>
                <TableCell>
                  <Badge variant="secondary">
                    {{ connections.driverById(profile.driverId)?.displayName ?? profile.driverId }}
                  </Badge>
                </TableCell>
                <TableCell class="font-mono text-xs">{{ param(profile, "host") }}</TableCell>
                <TableCell class="font-mono text-xs">{{ param(profile, "port") }}</TableCell>
                <TableCell class="font-mono text-xs">{{ param(profile, "database") }}</TableCell>
                <TableCell>
                  <Badge :variant="connections.isConnected(profile.id) ? 'default' : 'secondary'">
                    {{ connections.isConnected(profile.id) ? t('connections.connected') : t('connections.offline') }}
                  </Badge>
                </TableCell>
                <TableCell>
                  <div class="flex justify-end gap-1">
                    <Button
                      size="icon-sm"
                      variant="ghost"
                      :title="connections.isPinned(profile.id) ? t('common.unpin') : t('common.pin')"
                      @click="togglePin(profile)"
                    >
                      <Pin
                        class="size-3.5"
                        :class="connections.isPinned(profile.id) ? 'fill-current' : ''"
                      />
                      <span class="sr-only">{{ connections.isPinned(profile.id) ? t('common.unpin') : t('common.pin') }}</span>
                    </Button>
                    <Button
                      v-if="connections.isConnecting(profile.id)"
                      size="icon-sm"
                      variant="ghost"
                      :title="t('common.cancel')"
                      @click="connections.cancelConnect(profile.id)"
                    >
                      <Spinner class="size-3.5" />
                      <span class="sr-only">{{ t('common.cancel') }}</span>
                    </Button>
                    <Button
                      v-else-if="!connections.isConnected(profile.id)"
                      size="icon-sm"
                      variant="ghost"
                      :title="t('common.connect')"
                      @click="connectAndOpen(profile)"
                    >
                      <Plug class="size-3.5" />
                      <span class="sr-only">{{ t('common.connect') }}</span>
                    </Button>
                    <Button
                      v-else
                      size="icon-sm"
                      variant="ghost"
                      @click="disconnect(profile)"
                    >
                      <Unplug class="size-3.5" />
                      <span class="sr-only">{{ t('common.disconnect') }}</span>
                    </Button>
                    <Button size="icon-sm" variant="ghost" @click="openEdit(profile)">
                      <Pencil class="size-3.5" />
                      <span class="sr-only">{{ t('common.edit') }}</span>
                    </Button>
                    <Button size="icon-sm" variant="ghost" @click="remove(profile)">
                      <Trash2 class="size-3.5" />
                      <span class="sr-only">{{ t('common.delete') }}</span>
                    </Button>
                  </div>
                </TableCell>
              </TableRow>
            </ContextMenuTrigger>
            <ContextMenuContent>
              <ContextMenuItem v-if="connections.isConnected(profile.id)" @select="disconnect(profile)">
                {{ t('common.disconnect') }}
              </ContextMenuItem>
              <ContextMenuItem
                v-else-if="connections.isConnecting(profile.id)"
                @select="connections.cancelConnect(profile.id)"
              >
                {{ t('connections.cancelConnecting') }}
              </ContextMenuItem>
              <ContextMenuItem v-else @select="connectAndOpen(profile)">
                {{ t('common.connect') }}
              </ContextMenuItem>
              <ContextMenuItem @select="togglePin(profile)">
                {{ connections.isPinned(profile.id) ? t('common.unpin') : t('common.pin') }}
              </ContextMenuItem>
              <ContextMenuItem @select="openEdit(profile)">
                {{ t('common.edit') }}
              </ContextMenuItem>
              <ContextMenuItem @select="openExportData(profile.id)">
                {{ t('common.export') }}
              </ContextMenuItem>
              <ContextMenuItem @select="clone(profile)">
                {{ t('common.clone') }}
              </ContextMenuItem>
              <ContextMenuSeparator />
              <ContextMenuItem variant="destructive" @select="remove(profile)">
                {{ t('common.delete') }}
              </ContextMenuItem>
            </ContextMenuContent>
          </ContextMenu>
        </VueDraggable>
      </Table>
    </div>

    <ConnectionDialog v-model:open="dialogOpen" :profile="editing" />
  </div>
</template>
