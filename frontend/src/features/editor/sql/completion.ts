import {
  pickedCompletion,
  type Completion,
  type CompletionContext,
  type CompletionResult,
  type CompletionSource,
} from "@codemirror/autocomplete";
import type { EditorView } from "@codemirror/view";
import type { ColumnInfo, TableInfo } from "@/lib/wails";
import { sqlContext, type SqlContext, type SqlSource } from "./context.ts";
import type { SqlLanguage } from "./dialect.ts";

/** Names on the server, as one query tab sees them. Loaded on demand. */
export interface SqlCatalog {
  /** The database chosen for the tab; empty if none is. */
  currentDatabase(): string;
  databases(): Promise<string[]>;
  /** Tables of a database; without an argument, of the tab's current one. */
  tables(database?: string): Promise<TableInfo[]>;
  columns(table: TableInfo): Promise<ColumnInfo[]>;
}

// Order among options that match equally well.
const BOOST = { column: 40, source: 30, table: 20, namespace: 10, keyword: 0, function: -10, type: -20, outerScope: -5 };
const VALID_FOR = /^[\p{L}\p{N}_$]*$/u;

/**
 * Two sources, so keywords show at once while the catalog is still loading.
 * catalog is read on every request: the tab's database may change.
 */
export function sqlCompletionSources(language: SqlLanguage, catalog: () => SqlCatalog | undefined): CompletionSource[] {
  return [
    (request) => completeWords(language, request),
    async (request) => {
      const current = catalog();
      const context = current && sqlContext(request.state, request.pos, language.reserved);
      if (!context || !wantsNames(context, request)) {
        return null;
      }
      try {
        return result(context, await new Names(language, current, context).options());
      } catch (err) {
        // A lost connection must not get in the way of typing.
        console.warn("sql completion:", err);
        return null;
      }
    },
  ];
}

function wantsNames(context: SqlContext, request: CompletionContext): boolean {
  if (context.position === "clause" || context.position === "none") {
    return false;
  }
  return (
    request.explicit ||
    context.typed !== "" ||
    context.quote !== "" ||
    context.qualifier.length > 0 ||
    context.position !== "expression"
  );
}

function result(context: SqlContext, options: Completion[]): CompletionResult | null {
  if (options.length === 0) {
    return null;
  }
  return context.quote
    ? { from: context.from, to: context.to, options }
    : { from: context.from, options, validFor: VALID_FOR };
}

function completeWords(language: SqlLanguage, request: CompletionContext): CompletionResult | null {
  const context = sqlContext(request.state, request.pos, language.reserved);
  if (!context || context.quote || context.qualifier.length > 0 || (!context.typed && !request.explicit)) {
    return null;
  }
  if (context.position === "none" || context.position === "database") {
    return null;
  }
  const { syntax } = language;
  // Follow the case the user types in.
  const lower = context.typed !== "" && context.typed[0] === context.typed[0].toLowerCase();
  const cased = (word: string) => (lower ? word.toLowerCase() : word.toUpperCase());
  const options: Completion[] = [...(syntax.reservedWords ?? []), ...(syntax.keywords ?? [])].map((word) => ({
    label: cased(word),
    type: "keyword",
    boost: BOOST.keyword,
  }));
  if (context.position === "expression") {
    for (const name of syntax.functions ?? []) {
      const label = syntax.caseSensitiveFunctions ? name : cased(name);
      options.push({ label, type: "function", boost: BOOST.function, apply: applyFunction });
    }
    for (const name of syntax.types ?? []) {
      options.push({ label: name, type: "type", boost: BOOST.type });
    }
  }
  return result(context, options);
}

/** Inserts name() with the cursor between the parentheses. */
function applyFunction(view: EditorView, completion: Completion, from: number, to: number) {
  const hasParen = view.state.sliceDoc(to, to + 1) === "(";
  view.dispatch({
    changes: { from, to, insert: hasParen ? completion.label : `${completion.label}()` },
    selection: { anchor: from + completion.label.length + 1 },
    annotations: pickedCompletion.of(completion),
    userEvent: "input.complete",
  });
}

/** Finds a name as written; if there is none, ignores case. */
function find<T>(list: T[], name: string, of: (item: T) => string): T | undefined {
  return list.find((item) => of(item) === name) ?? list.find((item) => of(item).toLowerCase() === name.toLowerCase());
}

const same = (a: string, b: string) => a.toLowerCase() === b.toLowerCase();

class Names {
  private readonly language: SqlLanguage;
  private readonly catalog: SqlCatalog;
  private readonly context: SqlContext;
  private readonly byDatabase: boolean;

  constructor(language: SqlLanguage, catalog: SqlCatalog, context: SqlContext) {
    this.language = language;
    this.catalog = catalog;
    this.context = context;
    this.byDatabase = language.syntax.qualifier === "database";
  }

  async options(): Promise<Completion[]> {
    const { position, qualifier, sources } = this.context;
    if (qualifier.length > 0) {
      return this.members(qualifier);
    }
    if (position === "database") {
      return (await this.catalog.databases()).map((name) => this.option(name, "namespace", BOOST.namespace));
    }
    if (position === "table") {
      return [...this.cteOptions(), ...(await this.tableOptions()), ...(await this.namespaceOptions())];
    }
    if (sources.length > 0) {
      return [...(await this.sourceColumns()), ...this.sourceOptions()];
    }
    // No FROM yet: offer tables, so that table.column can be written first.
    return [...(await this.tableOptions()), ...(await this.namespaceOptions())];
  }

  private option(name: string, type: string, boost: number, extra: { detail?: string; info?: string; prefix?: string } = {}): Completion {
    const { quote } = this.context;
    const text = quote ? this.language.quote(name, quote) : this.language.ident(name);
    const completion: Completion = { label: quote ? text : name, type, boost, apply: (extra.prefix ?? "") + text };
    if (extra.detail) {
      completion.detail = extra.detail;
    }
    if (extra.info) {
      completion.info = extra.info;
    }
    return completion;
  }

  private async members(qualifier: string[]): Promise<Completion[]> {
    if (this.context.position !== "table") {
      const columns = await this.qualifiedColumns(qualifier);
      if (columns) {
        return columns;
      }
    }
    return (await this.tablesIn(qualifier)).map((table) => this.tableOption(table, false));
  }

  private async qualifiedColumns(qualifier: string[]): Promise<Completion[] | null> {
    const source =
      qualifier.length === 1 ? this.context.sources.find((s) => same(s.name, qualifier[0])) : undefined;
    if (source) {
      return this.columnOptions(await this.columnsOf(source));
    }
    const table = await this.resolve(qualifier);
    return table ? this.columnOptions(await this.catalog.columns(table)) : null;
  }

  private columnOptions(columns: Pick<ColumnInfo, "name" | "type" | "comment">[]): Completion[] {
    return columns.map((c) => this.option(c.name, "property", BOOST.column, { detail: c.type, info: c.comment }));
  }

  private async columnsOf(source: SqlSource): Promise<Pick<ColumnInfo, "name" | "type" | "comment">[]> {
    const cte = source.path.length === 1 ? this.context.ctes.find((c) => same(c.name, source.path[0])) : undefined;
    if (cte) {
      return cte.columns.map((name) => ({ name, type: "", comment: "" }));
    }
    const table = await this.resolve(source.path);
    return table ? this.catalog.columns(table) : [];
  }

  private async sourceColumns(): Promise<Completion[]> {
    const loaded = await Promise.all(
      this.context.sources.map(async (source) => ({ source, columns: await this.columnsOf(source) })),
    );
    const owners = new Map<string, number>();
    for (const { columns } of loaded) {
      for (const { name } of columns) {
        owners.set(name, (owners.get(name) ?? 0) + 1);
      }
    }
    return loaded.flatMap(({ source, columns }) =>
      columns.map((c) => {
        const ambiguous = (owners.get(c.name) ?? 0) > 1;
        return this.option(c.name, "property", BOOST.column + Math.max(source.depth, 0) * BOOST.outerScope, {
          detail: loaded.length > 1 ? [source.name, c.type].filter(Boolean).join(" · ") : c.type,
          info: c.comment,
          prefix: ambiguous ? `${this.language.ident(source.name)}.` : "",
        });
      }),
    );
  }

  private sourceOptions(): Completion[] {
    return this.context.sources.map((s) =>
      this.option(s.name, "variable", BOOST.source, { detail: s.hasAlias ? s.path.join(".") : "" }),
    );
  }

  private cteOptions(): Completion[] {
    return this.context.ctes.map((cte) => this.option(cte.name, "variable", BOOST.source, { detail: "CTE" }));
  }

  private async tableOptions(): Promise<Completion[]> {
    return (await this.catalog.tables()).map((table) => this.tableOption(table, true));
  }

  /**
   * qualify adds what the table cannot be named without: its schema or, while
   * no database is chosen, its database. PostgreSQL has no database prefix, so
   * there the database is only shown.
   */
  private tableOption(table: TableInfo, qualify: boolean): Completion {
    const outside = qualify && !this.byDatabase && table.schema !== this.language.syntax.defaultSchema;
    const database = qualify && !this.catalog.currentDatabase() ? (table.database ?? "") : "";
    const schema = outside ? table.schema : "";
    const prefix = this.byDatabase ? database : schema;
    return this.option(table.name, table.type === "view" ? "interface" : "class", BOOST.table + (outside ? BOOST.outerScope : 0), {
      detail: [database, schema].filter(Boolean).join("."),
      prefix: prefix ? `${this.language.ident(prefix)}.` : "",
    });
  }

  /** Databases only while none is chosen: otherwise they are noise next to its tables. */
  private async namespaceOptions(): Promise<Completion[]> {
    if (this.byDatabase && this.catalog.currentDatabase()) {
      return [];
    }
    const names = this.byDatabase
      ? await this.catalog.databases()
      : [...new Set((await this.catalog.tables()).map((t) => t.schema))].filter(Boolean);
    return names.map((name) => this.option(name, "namespace", BOOST.namespace));
  }

  /** Tables in a database or schema. A name the server does not have costs no request. */
  private async tablesIn(namespace: string[]): Promise<TableInfo[]> {
    const name = namespace[namespace.length - 1];
    if (!this.byDatabase) {
      const tables = await this.catalog.tables();
      const schema = find(tables, name, (t) => t.schema)?.schema;
      return tables.filter((t) => t.schema === schema);
    }
    const database = namespace.length === 1 && find(await this.catalog.databases(), name, (n) => n);
    return database ? this.catalog.tables(database) : [];
  }

  private async resolve(path: string[]): Promise<TableInfo | undefined> {
    if (path.length === 0) {
      return undefined;
    }
    const name = path[path.length - 1];
    if (path.length > 1) {
      return find(await this.tablesIn(path.slice(0, -1)), name, (t) => t.name);
    }
    const tables = await this.catalog.tables();
    const { defaultSchema } = this.language.syntax;
    return (
      find(tables.filter((t) => !defaultSchema || t.schema === defaultSchema), name, (t) => t.name) ??
      find(tables, name, (t) => t.name)
    );
  }
}
