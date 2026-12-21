<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from "vue";
import { useI18n } from "vue-i18n";
import { acceptCompletion, autocompletion } from "@codemirror/autocomplete";
import { defaultKeymap, history, historyKeymap, indentWithTab } from "@codemirror/commands";
import { Compartment, EditorState } from "@codemirror/state";
import { EditorView, highlightActiveLine, keymap, lineNumbers, placeholder } from "@codemirror/view";
import { useColorMode } from "@vueuse/core";
import { sqlCompletionSources, type SqlCatalog } from "@/features/editor/sql/completion";
import type { SqlLanguage } from "@/features/editor/sql/dialect";
import { completionTheme, editorTheme } from "@/features/editor/sql/theme";

const props = defineProps<{
  modelValue: string;
  language: SqlLanguage;
  /** Table and column names; without it only the language itself is completed. */
  catalog?: SqlCatalog;
}>();

const emit = defineEmits<{
  "update:modelValue": [value: string];
  run: [sql: string];
}>();

const host = ref<HTMLDivElement | null>(null);
const mode = useColorMode();
const { t, locale } = useI18n();
const themeComp = new Compartment();
const languageComp = new Compartment();
const placeholderComp = new Compartment();
let view: EditorView | undefined;

function themeExtensions() {
  return editorTheme(mode.value === "light");
}

function languageExtensions() {
  return [
    props.language.dialect,
    autocompletion({ override: sqlCompletionSources(props.language, () => props.catalog), icons: false }),
  ];
}

function placeholderExtension() {
  return placeholder(t("query.placeholder"));
}

function runSql(): string {
  if (!view) {
    return props.modelValue;
  }
  const sel = view.state.selection.main;
  if (sel.empty) {
    return view.state.doc.toString();
  }
  return view.state.sliceDoc(sel.from, sel.to);
}

function createEditor() {
  if (!host.value) {
    return;
  }
  view?.destroy();
  view = new EditorView({
    parent: host.value,
    state: EditorState.create({
      doc: props.modelValue,
      extensions: [
        lineNumbers(),
        highlightActiveLine(),
        history(),
        languageComp.of(languageExtensions()),
        placeholderComp.of(placeholderExtension()),
        keymap.of([
          // Before defaultKeymap, which binds Mod-Enter to "insert blank line".
          {
            key: "Mod-Enter",
            run: () => {
              emit("run", runSql());
              return true;
            },
          },
          ...defaultKeymap,
          ...historyKeymap,
          { key: "Tab", run: acceptCompletion },
          indentWithTab,
        ]),
        EditorView.updateListener.of((update) => {
          if (update.docChanged) {
            emit("update:modelValue", update.state.doc.toString());
          }
        }),
        EditorView.theme({
          "&": { height: "100%", fontSize: "13px" },
          ".cm-scroller": { overflow: "auto" },
          ".cm-content": { fontFamily: "var(--font-mono)" },
        }),
        completionTheme,
        themeComp.of(themeExtensions()),
      ],
    }),
  });
}

onMounted(createEditor);

watch(
  () => props.modelValue,
  (value) => {
    if (!view) {
      return;
    }
    if (value !== view.state.doc.toString()) {
      view.dispatch({
        changes: { from: 0, to: view.state.doc.length, insert: value },
      });
    }
  },
);

watch(mode, () => {
  view?.dispatch({
    effects: themeComp.reconfigure(themeExtensions()),
  });
});

watch(
  () => props.language,
  () => {
    view?.dispatch({
      effects: languageComp.reconfigure(languageExtensions()),
    });
  },
);

watch(locale, () => {
  view?.dispatch({
    effects: placeholderComp.reconfigure(placeholderExtension()),
  });
});

onBeforeUnmount(() => {
  view?.destroy();
  view = undefined;
});

defineExpose({ runSql });
</script>

<template>
  <div ref="host" class="h-full min-h-0 overflow-hidden" />
</template>
