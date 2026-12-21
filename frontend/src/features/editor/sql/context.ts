import { ensureSyntaxTree, syntaxTree } from "@codemirror/language";
import type { EditorState } from "@codemirror/state";
import type { SyntaxNode } from "@lezer/common";

/** A table, CTE or subquery the statement reads from or writes to. */
export type SqlSource = {
  /** Unquoted name parts, e.g. ["public", "users"]; empty for a subquery. */
  path: string[];
  /** Name that qualifies its columns: the alias, or the table name. */
  name: string;
  hasAlias: boolean;
  /** 0 is the query around the cursor, 1 the query around that one, ... */
  depth: number;
};

export type SqlCte = { name: string; columns: string[] };

/**
 * What the grammar allows at the cursor. "clause" is where only keywords make
 * sense: the start of a statement, or right after a table name.
 */
export type SqlPosition = "table" | "database" | "expression" | "clause" | "none";

export type SqlContext = {
  /** Range the completion replaces. */
  from: number;
  to: number;
  typed: string;
  /** Opening quote if the cursor is inside a quoted name, else "". */
  quote: string;
  /** Name parts before the cursor: ["public", "users"] for public.users.| */
  qualifier: string[];
  position: SqlPosition;
  sources: SqlSource[];
  ctes: SqlCte[];
};

type Token = {
  kind: "name" | "quoted" | "punct" | "other" | "cursor" | "group";
  text: string;
  lower: string;
  keyword: boolean;
  from: number;
  to: number;
  items: Token[];
};

const WORD = /^[\p{L}\p{N}_$]+$/u;
const WORD_END = /[\p{L}\p{N}_$]+$/u;
/** Enough text after the cursor to see the FROM of the current statement. */
const LOOKAHEAD = 10_000;
const PARSE_BUDGET_MS = 50;

const TABLE_WORDS = new Set(["from", "join", "into", "update", "table", "view", "references", "describe", "truncate"]);
const TABLE_LIST_WORDS = new Set(["from", "update"]);
const TABLE_FUNCTION_WORDS = new Set(["from", "join"]);
/** Words that may stand between a TABLE_WORD and the table name. */
const TABLE_MODIFIERS = new Set(["table", "only", "lateral", "if", "not", "exists", "ignore", "low_priority"]);
const NOT_TABLE_AFTER: Record<string, Set<string>> = {
  // FOR UPDATE, ON DUPLICATE KEY UPDATE, DO UPDATE, ON UPDATE CASCADE
  update: new Set(["for", "key", "do", "on"]),
  // IS DISTINCT FROM
  from: new Set(["distinct"]),
};
const DATABASE_WORDS = new Set(["use", "database"]);
const SET_OPERATORS = new Set(["union", "intersect", "except"]);

export function unquote(text: string): string {
  const close = text[0];
  const body = text.length > 1 && text.endsWith(close) ? text.slice(1, -1) : text.slice(1);
  return body.split(close + close).join(close);
}

/** Returns null where nothing should be completed: strings, comments, numbers. */
export function sqlContext(state: EditorState, pos: number, reserved: ReadonlySet<string>): SqlContext | null {
  const end = Math.min(state.doc.length, pos + LOOKAHEAD);
  const tree = ensureSyntaxTree(state, end, PARSE_BUDGET_MS) ?? syntaxTree(state);
  const word = wordAt(state, tree.resolveInner(pos, -1), pos);
  if (!word) {
    return null;
  }
  const { root, path } = group(statementTokens(state, tree.topNode, pos), word.from, pos);
  const scan = new Scan(reserved);
  const scopes = path.length > 0 ? path : [root];
  scopes.reverse().forEach((scope, depth) => scan.scope(scope, scopes[depth - 1], depth));

  const before = beforeCursor(scopes[0]);
  const qualifier = qualifierBefore(before);
  let position = scan.position;
  if (position === "expression" && qualifier.length === 0) {
    const last = before[before.length - 1];
    if (!last) {
      position = scopes.length === 1 ? "clause" : position;
    } else if (last.kind === "name" && DATABASE_WORDS.has(last.lower)) {
      position = "database";
    }
  }
  return { ...word, qualifier, position, sources: scan.sources, ctes: scan.ctes };
}

function wordAt(state: EditorState, node: SyntaxNode, pos: number) {
  const text = state.sliceDoc(node.from, node.to);
  switch (node.name) {
    case "LineComment":
    case "String":
    case "Number":
    case "Bits":
    case "Bytes":
    case "SpecialVar":
      return null;
    case "BlockComment":
      if (pos < node.to || !text.endsWith("*/")) {
        return null;
      }
      break;
    case "QuotedIdentifier": {
      const closed = text.length > 1 && text.endsWith(text[0]);
      if (closed && pos === node.to) {
        return null;
      }
      return {
        from: node.from,
        to: closed ? node.to : pos,
        typed: state.sliceDoc(node.from + 1, pos),
        quote: text[0],
      };
    }
  }
  const line = state.doc.lineAt(pos);
  const typed = WORD_END.exec(line.text.slice(0, pos - line.from))?.[0] ?? "";
  if (/^\p{N}/u.test(typed)) {
    return null;
  }
  return { from: pos - typed.length, to: pos, typed, quote: "" };
}

function statementTokens(state: EditorState, top: SyntaxNode, pos: number): Token[] {
  let statement = top.childBefore(pos);
  while (statement && statement.name !== "Statement") {
    statement = statement.prevSibling;
  }
  if (!statement || (statement.to <= pos && state.sliceDoc(statement.to - 1, statement.to) === ";")) {
    return [];
  }
  const tokens: Token[] = [];
  statement.cursor().iterate((node) => {
    if (node.name === "LineComment" || node.name === "BlockComment") {
      return false;
    }
    if (node.node.firstChild || node.from === node.to) {
      return;
    }
    const text = state.sliceDoc(node.from, node.to);
    const token = makeToken(node.name, text, node.from, node.to);
    const last = tokens[tokens.length - 1];
    // The lexer splits _id and non-ASCII names into several nodes.
    if (last?.kind === "name" && token.kind === "name" && last.to === token.from) {
      tokens[tokens.length - 1] = makeToken("Identifier", last.text + text, last.from, token.to);
    } else {
      tokens.push(token);
    }
  });
  return tokens;
}

function makeToken(node: string, text: string, from: number, to: number): Token {
  const kind =
    node === "QuotedIdentifier"
      ? "quoted"
      : node === "String" || node === "Number"
        ? "other"
        : WORD.test(text)
          ? "name"
          : "punct";
  const value = kind === "quoted" ? unquote(text) : text;
  return { kind, text: value, lower: value.toLowerCase(), keyword: node === "Keyword", from, to, items: [] };
}

function marker(kind: "cursor" | "group", at: number): Token {
  return { kind, text: "", lower: "", keyword: false, from: at, to: at, items: [] };
}

/**
 * Nests tokens by parentheses and puts a cursor token in place of the word
 * being typed. path lists the groups around the cursor, outermost first.
 */
function group(tokens: Token[], from: number, pos: number): { root: Token; path: Token[] } {
  const root = marker("group", 0);
  const stack = [root];
  let path: Token[] = [];
  const placeCursor = () => {
    stack[stack.length - 1].items.push(marker("cursor", pos));
    path = [...stack];
  };
  for (const token of tokens) {
    if (path.length === 0 && token.from >= pos) {
      placeCursor();
    }
    if (token.to > from && token.from < pos) {
      continue;
    }
    if (token.kind === "punct" && token.text === "(") {
      const next = marker("group", token.from);
      stack[stack.length - 1].items.push(next);
      stack.push(next);
    } else if (token.kind === "punct" && token.text === ")") {
      if (stack.length > 1) {
        stack.pop();
      }
    } else {
      stack[stack.length - 1].items.push(token);
    }
  }
  if (path.length === 0) {
    placeCursor();
  }
  return { root, path };
}

function beforeCursor(scope: Token): Token[] {
  return scope.items.slice(0, scope.items.findIndex((t) => t.kind === "cursor"));
}

function isDot(token: Token | undefined): boolean {
  return token?.kind === "punct" && token.text === ".";
}

function isName(token: Token | undefined): token is Token {
  return token?.kind === "name" || token?.kind === "quoted";
}

function qualifierBefore(tokens: Token[]): string[] {
  const parts: string[] = [];
  for (let i = tokens.length - 1; isDot(tokens[i]) && isName(tokens[i - 1]); i -= 2) {
    parts.unshift(tokens[i - 1].text);
  }
  return parts;
}

/** Collects tables and CTEs scope by scope, and the grammar position of the cursor. */
class Scan {
  readonly sources: SqlSource[] = [];
  readonly ctes: SqlCte[] = [];
  position: SqlPosition = "expression";
  private readonly reserved: ReadonlySet<string>;
  private items: Token[] = [];
  private depth = 0;

  constructor(reserved: ReadonlySet<string>) {
    this.reserved = reserved;
  }

  /** inner is the group on the way to the cursor, unless the cursor is here. */
  scope(scope: Token, inner: Token | undefined, depth: number) {
    this.readCtes(scope.items);
    this.depth = depth;
    this.items = setOperand(scope.items, (t) => (inner ? t === inner : t.kind === "cursor"));
    for (let i = 0; i < this.items.length; ) {
      i = this.startsTables(i) ? this.readTables(i) : i + 1;
    }
  }

  private startsTables(i: number): boolean {
    const token = this.items[i];
    const prev = this.items[i - 1];
    if (token.kind !== "name" || isDot(prev)) {
      return false;
    }
    if (token.lower === "desc") {
      return i === 0;
    }
    return TABLE_WORDS.has(token.lower) && !NOT_TABLE_AFTER[token.lower]?.has(prev?.lower ?? "");
  }

  private readTables(start: number): number {
    const word = this.items[start].lower;
    let i = start + 1;
    for (;;) {
      while (this.items[i]?.kind === "name" && TABLE_MODIFIERS.has(this.items[i].lower)) {
        i++;
      }
      i = this.readTable(i, TABLE_FUNCTION_WORDS.has(word));
      const next = this.items[i];
      if (!TABLE_LIST_WORDS.has(word) || next?.kind !== "punct" || next.text !== ",") {
        return i;
      }
      i++;
    }
  }

  private readTable(start: number, allowFunction: boolean): number {
    let i = start;
    const path: string[] = [];
    if (this.items[i]?.kind === "group") {
      i++;
    } else {
      for (;;) {
        const part = this.items[i];
        if (part?.kind === "cursor") {
          this.position = "table";
          return i + 1;
        }
        if (!isName(part) || (path.length === 0 && this.isReserved(part))) {
          return i;
        }
        path.push(part.text);
        i++;
        if (!isDot(this.items[i])) {
          break;
        }
        i++;
      }
      if (allowFunction && this.items[i]?.kind === "group") {
        path.length = 0;
        i++;
      }
    }
    return this.readAlias(i, path);
  }

  private readAlias(start: number, path: string[]): number {
    let i = start;
    let alias = "";
    const explicit = this.items[i]?.kind === "name" && this.items[i].lower === "as";
    if (explicit) {
      i++;
    }
    const token = this.items[i];
    if (token?.kind === "cursor") {
      this.position = explicit ? "none" : "clause";
      i++;
    } else if (isName(token) && (explicit || token.kind === "quoted" || !(token.keyword || this.isReserved(token)))) {
      alias = token.text;
      i++;
      if (this.items[i]?.kind === "cursor") {
        this.position = "clause";
      }
    }
    const name = alias || path[path.length - 1];
    if (name) {
      this.sources.push({ path, name, hasAlias: alias !== "", depth: this.depth });
    }
    return i;
  }

  /** name [(columns)] AS [[NOT] MATERIALIZED] (query) */
  private readCtes(items: Token[]) {
    if (!items.some((t) => t.kind === "name" && t.lower === "with")) {
      return;
    }
    items.forEach((token, at) => {
      if (!isName(token) || this.isReserved(token)) {
        return;
      }
      let i = at + 1;
      const columns = items[i]?.kind === "group" ? items[i++].items.filter(isName).map((t) => t.text) : [];
      if (items[i++]?.lower !== "as") {
        return;
      }
      while (items[i]?.lower === "not" || items[i]?.lower === "materialized") {
        i++;
      }
      if (items[i]?.kind === "group") {
        this.ctes.push({ name: token.text, columns });
      }
    });
  }

  private isReserved(token: Token): boolean {
    return token.kind === "name" && this.reserved.has(token.lower);
  }
}

/** The SELECT of a UNION / INTERSECT / EXCEPT chain that holds the cursor. */
function setOperand(items: Token[], holdsCursor: (t: Token) => boolean): Token[] {
  const at = items.findIndex(holdsCursor);
  const isOperator = (t: Token) => t.kind === "name" && SET_OPERATORS.has(t.lower);
  let start = at;
  while (start > 0 && !isOperator(items[start - 1])) {
    start--;
  }
  let end = at;
  while (end < items.length && !isOperator(items[end])) {
    end++;
  }
  return items.slice(start, end);
}
