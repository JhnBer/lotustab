import type { LocaleMessage } from "@intlify/core-base";
import { createI18n, type VueMessageType } from "vue-i18n";

export const LOCALE_OPTIONS = [
  { id: "en", name: "English" },
  { id: "zh-CN", name: "简体中文" },
  { id: "ja", name: "日本語" },
  { id: "es", name: "Español" },
  { id: "pt-BR", name: "Português (BR)" },
] as const;

export type AppLocale = (typeof LOCALE_OPTIONS)[number]["id"];

export const LOCALES = LOCALE_OPTIONS.map((item) => item.id) as readonly AppLocale[];

export const LOCALE_STORAGE_KEY = "lotustab.locale";

export function isAppLocale(value: unknown): value is AppLocale {
  return typeof value === "string" && (LOCALES as readonly string[]).includes(value);
}

const TRADITIONAL_CHINESE_REGIONS = new Set(["TW", "HK", "MO"]);

type ParsedTag = { lang: string; script?: string; region?: string };

function parseTag(tag: string): ParsedTag | null {
  const parts = tag.trim().replace(/_/g, "-").split("-").filter(Boolean);
  const lang = parts[0]?.toLowerCase();
  if (!lang || !/^[a-z]{2,3}$/.test(lang)) {
    return null;
  }
  const rest = parts.slice(1);
  const script = rest.find((part) => /^[a-z]{4}$/i.test(part))?.toLowerCase();
  const region = rest.find((part) => /^([a-z]{2}|\d{3})$/i.test(part))?.toUpperCase();
  return { lang, script: script ?? implicitScript(lang, region), region };
}

// Chinese tags often omit the script (zh-TW, zh-CN). Simplified and Traditional
// are different writing systems, so never match one to the other.
function implicitScript(lang: string, region: string | undefined): string | undefined {
  if (lang !== "zh") {
    return undefined;
  }
  return region && TRADITIONAL_CHINESE_REGIONS.has(region) ? "hant" : "hans";
}

/**
 * Picks the first OS language that LotusTab ships, or null.
 * tags are BCP 47 (or POSIX) language tags, most preferred first.
 * An exact tag wins; otherwise the language must match and, when both sides
 * have one, the script too (zh-Hant-TW is not offered zh-CN).
 */
export function matchLocale(tags: readonly string[]): AppLocale | null {
  const shipped = LOCALES.map((id) => ({ id, tag: parseTag(id) }));
  for (const raw of tags) {
    const want = parseTag(raw);
    if (!want) {
      continue;
    }
    const normalized = raw.trim().replace(/_/g, "-").toLowerCase();
    const exact = shipped.find((item) => item.id.toLowerCase() === normalized);
    if (exact) {
      return exact.id;
    }
    const sameLanguage = shipped.find(
      (item) =>
        item.tag?.lang === want.lang &&
        (item.tag.script === undefined || want.script === undefined || item.tag.script === want.script),
    );
    if (sameLanguage) {
      return sameLanguage.id;
    }
  }
  return null;
}

export function readStoredLocale(): AppLocale {
  try {
    const stored = localStorage.getItem(LOCALE_STORAGE_KEY);
    return isAppLocale(stored) ? stored : "en";
  } catch {
    return "en";
  }
}

type LocaleCatalog = { [key: string]: string | LocaleCatalog };

const catalogs = import.meta.glob<LocaleCatalog>("./locales/*.json", {
  eager: true,
  import: "default",
});

function catalogId(path: string): string {
  const slash = path.lastIndexOf("/");
  const name = slash === -1 ? path : path.slice(slash + 1);
  return name.endsWith(".json") ? name.slice(0, -".json".length) : name;
}

function localeMessages(): { [K in AppLocale]: LocaleMessage<VueMessageType> } {
  const fileIds = Object.keys(catalogs).map(catalogId);
  const optionIds = LOCALES;
  const files = new Set(fileIds);
  const options = new Set<string>(optionIds);
  const missingFiles = optionIds.filter((id) => !files.has(id));
  const extraFiles = fileIds.filter((id) => !options.has(id));
  if (missingFiles.length > 0 || extraFiles.length > 0) {
    throw new Error(
      `locale catalogs and LOCALE_OPTIONS differ: missing files ${missingFiles.join(", ") || "none"}; extra files ${extraFiles.join(", ") || "none"}`,
    );
  }

  const messages = {} as { [K in AppLocale]: LocaleMessage<VueMessageType> };
  for (const [path, catalog] of Object.entries(catalogs)) {
    const id = catalogId(path);
    if (!isAppLocale(id)) {
      throw new Error(`unexpected locale catalog ${path}`);
    }
    messages[id] = catalog as LocaleMessage<VueMessageType>;
  }
  return messages;
}

export const i18n = createI18n({
  legacy: false,
  locale: readStoredLocale(),
  fallbackLocale: "en",
  messages: localeMessages(),
  missingWarn: false,
  fallbackWarn: false,
});

export function translate(key: string, params?: Record<string, unknown>): string {
  return params ? i18n.global.t(key, params) : i18n.global.t(key);
}
