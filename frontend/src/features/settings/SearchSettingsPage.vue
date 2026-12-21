<script setup lang="ts">
import { useI18n } from "vue-i18n";
import { Badge } from "@/components/ui/badge";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { useSettingsStore } from "@/stores/settings";

const { t } = useI18n();
const settings = useSettingsStore();
</script>

<template>
  <div class="h-full overflow-y-auto">
  <section class="mx-auto flex w-full max-w-lg flex-col gap-8 px-4 py-4">
    <h1 class="text-lg font-medium">{{ t('settings.quickSearch') }}</h1>

    <div class="flex items-center justify-between gap-4">
      <div class="min-w-0">
        <Label for="settings-mark-offline">{{ t('settings.markOffline') }}</Label>
        <p class="text-muted-foreground mt-1 text-xs">{{ t('settings.markOfflineHelp') }}</p>
      </div>
      <Switch
        id="settings-mark-offline"
        :model-value="settings.markOfflineInSearch"
        @update:model-value="(value) => settings.setMarkOfflineInSearch(Boolean(value))"
      />
    </div>

    <div class="flex items-center justify-between gap-4">
      <div class="min-w-0">
        <div class="flex flex-wrap items-center gap-2">
          <Label for="settings-search-disconnected">{{ t('settings.searchDisconnected') }}</Label>
          <Badge variant="secondary">{{ t('settings.comingSoon') }}</Badge>
        </div>
        <p class="text-muted-foreground mt-1 text-xs">{{ t('settings.searchDisconnectedHelp') }}</p>
      </div>
      <Switch id="settings-search-disconnected" :model-value="false" disabled />
    </div>
  </section>
  </div>
</template>
