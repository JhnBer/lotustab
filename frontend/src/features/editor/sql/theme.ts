import { HighlightStyle, syntaxHighlighting } from "@codemirror/language";
import type { Extension } from "@codemirror/state";
import { oneDark } from "@codemirror/theme-one-dark";
import { EditorView } from "@codemirror/view";
import { tags } from "@lezer/highlight";

const lightHighlight = HighlightStyle.define([
  { tag: tags.keyword, color: "#a626a4" },
  { tag: tags.typeName, color: "#986801" },
  { tag: tags.standard(tags.name), color: "#4078f2" },
  { tag: [tags.string, tags.special(tags.string)], color: "#3f8f3e" },
  { tag: [tags.number, tags.bool, tags.null], color: "#b35900" },
  { tag: tags.special(tags.name), color: "#c0392b" },
  { tag: tags.operator, color: "#0f7a8a" },
  { tag: tags.comment, color: "#7f8490", fontStyle: "italic" },
]);

const light: Extension = [EditorView.theme({}, { dark: false }), syntaxHighlighting(lightHighlight)];

export function editorTheme(isLight: boolean): Extension {
  return isLight ? light : oneDark;
}

/** The completion list looks like the app's popovers in both modes. */
export const completionTheme = EditorView.theme({
  ".cm-tooltip.cm-tooltip-autocomplete, .cm-tooltip.cm-completionInfo": {
    backgroundColor: "var(--popover)",
    color: "var(--popover-foreground)",
    border: "1px solid var(--border)",
    borderRadius: "var(--radius)",
    overflow: "hidden",
  },
  ".cm-tooltip.cm-tooltip-autocomplete > ul": {
    fontFamily: "var(--font-mono)",
    fontSize: "12px",
    maxHeight: "16rem",
  },
  ".cm-tooltip.cm-tooltip-autocomplete > ul > li": { padding: "2px 8px" },
  ".cm-tooltip.cm-tooltip-autocomplete > ul > li[aria-selected]": {
    backgroundColor: "var(--accent)",
    color: "var(--accent-foreground)",
  },
  ".cm-completionDetail": { color: "var(--muted-foreground)", fontStyle: "normal" },
});
