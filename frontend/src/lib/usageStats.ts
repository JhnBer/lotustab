import { watch } from "vue";
import { TelemetryService } from "@/lib/wails";
import { useSettingsStore } from "@/stores/settings";

/** The backend sends at most once a day; hourly calls cover sessions that pass midnight. */
const INTERVAL_MS = 60 * 60 * 1000;

let started = false;

/** Sends the anonymous daily usage report from the main window while the setting is on. */
export function startUsageStats(): void {
  if (started) {
    return;
  }
  started = true;
  const settings = useSettingsStore();
  let timer: ReturnType<typeof setInterval> | null = null;

  const report = () => {
    void TelemetryService.Report(settings.locale).catch(() => {});
  };

  watch(
    () => settings.sendUsageStats,
    (on) => {
      if (timer) {
        clearInterval(timer);
        timer = null;
      }
      if (on) {
        report();
        timer = setInterval(report, INTERVAL_MS);
      }
    },
    { immediate: true },
  );
}
