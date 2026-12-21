<script setup lang="ts">
import { computed, onMounted } from "vue";
import { useI18n } from "vue-i18n";
import { useColorMode } from "@vueuse/core";
import { useRoute, useRouter } from "vue-router";
import { toast } from "@/lib/toast";
import { Events, Window } from "@wailsio/runtime";
import AppResizableLayout from "@/components/AppResizableLayout.vue";
import AppSidebarRail from "@/components/app-sidebar/AppSidebarRail.vue";
import {
  Breadcrumb,
  BreadcrumbItem,
  BreadcrumbLink,
  BreadcrumbList,
  BreadcrumbPage,
  BreadcrumbSeparator,
} from "@/components/ui/breadcrumb";
import { Separator } from "@/components/ui/separator";
import {
  SidebarProvider,
  SidebarTrigger,
} from "@/components/ui/sidebar";
import { Toaster } from "@/components/ui/sonner";
import { useBlockHistoryBackspace } from "@/composables/useBlockHistoryBackspace";
import { useConnectionTint } from "@/composables/useConnectionTint";
import { useExportData } from "@/composables/useExportData";
import { useImportData } from "@/composables/useImportData";
import { suggestSystemLocale } from "@/composables/useSystemLocaleHint";
import { useTitleBarHeight } from "@/composables/useTitleBarHeight";
import { useWorkspaceShortcuts } from "@/composables/useWorkspaceShortcuts";
import HostKeyDialog from "@/features/connections/HostKeyDialog.vue";
import ExportDataDialog from "@/features/export/ExportDataDialog.vue";
import ImportDataDialog from "@/features/import/ImportDataDialog.vue";
import SearchEverywhere from "@/features/search/SearchEverywhere.vue";
import { errorMessage } from "@/lib/errors";
import { startUsageStats } from "@/lib/usageStats";
import { WindowsService } from "@/lib/wails";
import { useConnectionsStore } from "@/stores/connections";
import { useQueryStore, type WorkspaceSnapshot } from "@/stores/query";
import { useUpdatesStore } from "@/stores/updates";

useColorMode({ initialValue: "dark" });

const route = useRoute();
const { t } = useI18n();
const router = useRouter();
const connections = useConnectionsStore();
const queries = useQueryStore();
const updates = useUpdatesStore();
const { tintClass: headerTint } = useConnectionTint();
const { open: exportDataOpen, presetProfileId, presetDatabase, openExportData } =
  useExportData();
const {
  open: importDataOpen,
  presetProfileId: importProfileId,
  presetDatabase: importDatabase,
  openImportData,
} = useImportData();
const { runShortcut } = useWorkspaceShortcuts();
useBlockHistoryBackspace();
const titlebarHeight = useTitleBarHeight();

const settingsPage = computed(() => route.path.startsWith("/settings"));

const pageTitle = computed(() => {
  const titleKey = route.meta.titleKey;
  return typeof titleKey === "string" ? t(titleKey) : t("nav.product");
});

const minimalChrome = computed(() => route.meta.chrome === "minimal");

function restoreHandoff(raw: string | null | undefined): boolean {
  if (!raw) {
    return false;
  }
  try {
    queries.restore(JSON.parse(raw) as WorkspaceSnapshot);
    return true;
  } catch {
    return false;
  }
}

let localeHintShown = false;

function bindMainWindow() {
  updates.bindMainWindow();
  startUsageStats();
  if (!localeHintShown) {
    localeHintShown = true;
    void suggestSystemLocale();
  }
}

onMounted(async () => {
  const shot = import.meta.env.VITE_SHOTS === "1" && new URLSearchParams(location.search).has("shot");
  await updates.loadInfo();
  try {
    await connections.refresh();
  } catch (err) {
    if (shot) {
      document.documentElement.dataset.shotError = errorMessage(err);
      return;
    }
    toast.error(errorMessage(err), { copy: true });
    updates.bindMainWindow();
  }
  if (shot) {
    const { runShot } = await import("@/shots/director");
    await runShot();
    return;
  }
  Events.On("open:export-data", () => {
    openExportData();
  });
  Events.On("open:import-data", () => {
    openImportData();
  });
  try {
    const name = await Window.Name();
    if (name.startsWith("value-")) {
      if (route.path !== "/value") {
        const id = name.slice("value-".length);
        await router.replace({ path: "/value", query: { id } });
      }
      return;
    }
    if (name.startsWith("conn-")) {
      const id = name.slice("conn-".length);
      const profile = connections.profiles.find((p) => p.id === id);
      connections.select(id);
      if (!restoreHandoff(await WindowsService.TakeHandoff(id)) && profile) {
        queries.openForProfile(id, profile.name);
      }
      await router.replace("/query");
      Events.On("workspace:handoff", () => {
        void WindowsService.TakeHandoff(id).then((next) => {
          restoreHandoff(next);
        });
      });
      return;
    }
    bindMainWindow();
  } catch {
    // Main window / non-Wails preview.
    bindMainWindow();
  }
  if (route.path === "/value") {
    return;
  }
  if (connections.selectedId) {
    await router.replace("/query");
  }
});
</script>

<template>
  <div class="flex h-full min-h-0 flex-col">
    <HostKeyDialog />
    <template v-if="minimalChrome">
      <RouterView v-slot="{ Component }">
        <component :is="Component" class="h-full min-h-0 flex-1" />
      </RouterView>
      <Toaster rich-colors position="bottom-right" />
    </template>
    <template v-else>
      <div
        v-if="titlebarHeight > 0"
        class="drag-region bg-background shrink-0"
        :style="{ height: 'var(--titlebar-height)' }"
      />
      <SidebarProvider
        class="flex h-full min-h-0 flex-1 overflow-hidden"
      >
        <AppSidebarRail />
        <AppResizableLayout>
          <header
            class="drag-region sticky top-0 flex h-12 shrink-0 items-center gap-2 border-b px-4 transition-[width,height] ease-linear"
            :class="headerTint || 'bg-background'"
          >
            <div class="flex min-w-0 flex-1 items-center gap-2" style="--wails-draggable: no-drag">
              <SidebarTrigger class="-ml-1" />
              <Separator
                orientation="vertical"
                class="mr-2 data-[orientation=vertical]:h-12"
              />
              <Breadcrumb>
                <BreadcrumbList>
                  <BreadcrumbItem class="hidden md:block">
                    <BreadcrumbLink as-child>
                      <RouterLink to="/connections">{{ t('nav.product') }}</RouterLink>
                    </BreadcrumbLink>
                  </BreadcrumbItem>
                  <BreadcrumbSeparator class="hidden md:block" />
                  <BreadcrumbItem>
                    <BreadcrumbPage>{{ pageTitle }}</BreadcrumbPage>
                  </BreadcrumbItem>
                </BreadcrumbList>
              </Breadcrumb>
            </div>
          </header>
          <div
            class="flex min-h-0 flex-1 flex-col overflow-hidden"
            :class="settingsPage ? '' : 'p-4'"
          >
            <RouterView v-slot="{ Component }">
              <component :is="Component" class="h-full min-h-0 flex-1" />
            </RouterView>
          </div>
        </AppResizableLayout>
        <Toaster rich-colors position="bottom-right" />
      </SidebarProvider>
      <ExportDataDialog
        v-model:open="exportDataOpen"
        :profile-id="presetProfileId"
        :database="presetDatabase"
      />
      <ImportDataDialog
        v-model:open="importDataOpen"
        :profile-id="importProfileId"
        :database="importDatabase"
      />
      <SearchEverywhere :run-shortcut="runShortcut" />
    </template>
  </div>
</template>
