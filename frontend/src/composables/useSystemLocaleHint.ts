import { i18n, LOCALE_OPTIONS, matchLocale, translate, type AppLocale } from "@/i18n";
import { toast } from "@/lib/toast";
import { SystemService } from "@/lib/wails";
import { useSettingsStore } from "@/stores/settings";

/** The shipped locale that matched the OS last time the hint was closed (or was already active). */
const PROMPTED_KEY = "lotustab.localePromptedFor";

function readPrompted(): string | null {
  try {
    return localStorage.getItem(PROMPTED_KEY);
  } catch {
    return null;
  }
}

function writePrompted(locale: AppLocale) {
  try {
    localStorage.setItem(PROMPTED_KEY, locale);
  } catch {
    // Storage unavailable: the hint may show again next launch.
  }
}

/**
 * Main window only. When the OS prefers a language LotusTab ships and the UI is
 * in another one, shows a toast in both languages (current first, then the
 * suggested one) with a button that switches to the suggested language.
 * Shown once per matched language: on first launch, or after an update adds the
 * user's language. It stays until the user closes it.
 */
export async function suggestSystemLocale() {
  let tags: string[] | null;
  try {
    tags = await SystemService.PreferredLocales();
  } catch {
    return;
  }
  const match = matchLocale(tags ?? []);
  if (!match) {
    return;
  }
  const settings = useSettingsStore();
  const prompted = readPrompted();
  if (match === settings.locale) {
    if (prompted !== match) {
      writePrompted(match);
    }
    return;
  }
  if (prompted === match) {
    return;
  }
  const language = LOCALE_OPTIONS.find((option) => option.id === match)?.name ?? match;
  // Written in the suggested language for someone who may not read the current one.
  const inSuggested = (key: string) => i18n.global.t(key, { language }, { locale: match });
  toast.info(translate("localePrompt.message", { language }), {
    description: inSuggested("localePrompt.message"),
    duration: Number.POSITIVE_INFINITY,
    clamp: false,
    actionStyle: "button",
    action: {
      label: inSuggested("localePrompt.try"),
      onClick: () => {
        settings.setLocale(match);
      },
    },
    onDismiss: () => {
      writePrompted(match);
    },
  });
}
