// Videos: a start shot from the catalog, then steps a player performs with a visible cursor.
// Steps name things by i18n key, element id, or text that is the same in every language
// (connection names, driver names, language names), so one script records every locale.
import type { ShotCall } from "./catalog";

export type VideoContext = {
  locale: string;
  theme: "light" | "dark";
  /** Native name of a locale, as the language list shows it ("日本語"). */
  localeName: (id: string) => string;
};

type Dynamic<T> = T | ((ctx: VideoContext) => T);

/**
 * A CSS selector, or an element found by ARIA role or text.
 * `key` is an i18n key translated into the video's language; `name` / `literal` are used as is.
 * `in` limits the search to inside a CSS selector, `nth` picks among several matches.
 */
export type Target =
  | string
  | { role: string; key?: string; name?: string; exact?: boolean; in?: string; nth?: number }
  | { text: string; in?: string; nth?: number; exact?: boolean }
  | { literal: string; in?: string; nth?: number; exact?: boolean };

/** An entry of the open list: its position, its exact text, or an i18n key. */
export type OptionChoice = number | string | { key: string };

export type Step =
  | { wait: number }
  | { click: Target; right?: boolean }
  | { hover: Target }
  /** Clicks the field, selects what is in it when `replace` is set, and types like a person. */
  | { type: Target; text: Dynamic<string>; replace?: boolean }
  /** Opens a select or combobox and clicks an entry of its list. */
  | { pick: Target; option: Dynamic<OptionChoice> }
  /** Waits until the target is on screen (a toast, a finished progress). */
  | { waitFor: Target; timeout?: number };

export type Video = {
  id: string;
  start: string | ShotCall;
  steps: Step[];
};

export type VideoScenario = {
  id: string;
  videos: Video[];
};
