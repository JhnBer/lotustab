<script setup lang="ts">
import { computed } from "vue";
import { useI18n } from "vue-i18n";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { hostKeyPrompts } from "@/lib/hostKey";

const { t } = useI18n();
const prompt = computed(() => hostKeyPrompts.value[0]);
const changed = computed(() => prompt.value?.issue.code === "ssh_host_key_mismatch");

function onOpenChange(open: boolean) {
  if (!open) {
    prompt.value?.answer(false);
  }
}
</script>

<template>
  <Dialog :open="Boolean(prompt)" @update:open="onOpenChange">
    <DialogContent v-if="prompt" class="sm:max-w-md">
      <DialogHeader>
        <DialogTitle>
          {{ t(changed ? 'ssh.hostKey.title' : 'ssh.hostKey.unknownTitle') }}
        </DialogTitle>
        <DialogDescription>
          {{ t(changed ? 'ssh.hostKey.warning' : 'ssh.hostKey.unknownWarning', { address: prompt.issue.address }) }}
        </DialogDescription>
      </DialogHeader>
      <dl class="grid gap-2 text-sm">
        <div v-if="prompt.issue.via">
          <dt class="text-muted-foreground">{{ t('ssh.jumpHost') }}</dt>
          <dd class="font-mono text-xs break-all select-text">{{ prompt.issue.via }}</dd>
        </div>
        <div v-if="changed">
          <dt class="text-muted-foreground">{{ t('ssh.hostKey.saved') }}</dt>
          <dd
            v-for="fingerprint in prompt.issue.knownFingerprints"
            :key="fingerprint"
            class="font-mono text-xs break-all select-text"
          >
            {{ fingerprint }}
          </dd>
        </div>
        <div>
          <dt class="text-muted-foreground">{{ t('ssh.hostKey.received') }} ({{ prompt.issue.keyType }})</dt>
          <dd class="font-mono text-xs break-all select-text">{{ prompt.issue.fingerprint }}</dd>
        </div>
      </dl>
      <DialogFooter>
        <Button variant="outline" @click="prompt.answer(false)">
          {{ t('common.cancel') }}
        </Button>
        <Button :variant="changed ? 'destructive' : 'default'" @click="prompt.answer(true)">
          {{ t(changed ? 'ssh.hostKey.connectAnyway' : 'ssh.hostKey.trust') }}
        </Button>
      </DialogFooter>
    </DialogContent>
  </Dialog>
</template>
