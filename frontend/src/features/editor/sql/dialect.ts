import { SQLDialect } from "@codemirror/lang-sql";
import type { DriverInfo, SQLSyntax } from "@/lib/wails";

/** A driver's SQL as the editor uses it: parser, vocabulary and name quoting. */
export type SqlLanguage = {
  dialect: SQLDialect;
  syntax: SQLSyntax;
  reserved: ReadonlySet<string>;
  /** Quotes a name only when it would not survive bare. */
  ident: (name: string) => string;
  quote: (name: string, quote?: string) => string;
};

const words = (list: string) => list.split(" ");

/** For drivers that do not describe their syntax. */
const STANDARD: SQLSyntax = {
  keywords: words(
    "add alter begin cascade commit database delete drop explain if index insert key replace rollback schema set show " +
      "temporary transaction truncate update use values view",
  ),
  reservedWords: words(
    "all and as asc between by case check constraint create cross default desc distinct else end except exists foreign " +
      "from full group having in inner intersect into is join left like limit natural not null offset on or order outer " +
      "primary references right select table then union unique using when where with",
  ),
  types: words("bigint boolean char date decimal double float int integer numeric real smallint text time timestamp varchar"),
  functions: words("abs avg cast coalesce concat count length lower max min nullif round substring sum trim upper"),
  caseSensitiveFunctions: false,
  identifierQuotes: '"',
  foldsIdentifiers: false,
  backslashEscapes: false,
  doubleQuotedStrings: false,
  dollarQuotedStrings: false,
  hashComments: false,
  spaceAfterDashes: false,
  operatorChars: "*+-%<>!=&|~^/",
  variablePrefixes: "?",
  qualifier: "schema" as SQLSyntax["qualifier"],
  defaultSchema: "",
};

const languages = new Map<string, SqlLanguage>();

/**
 * Cached by driver id: the syntax is fixed for the life of the app, while the
 * DriverInfo objects are replaced on every refresh of the connection list.
 */
export function sqlLanguageFor(driver: DriverInfo | undefined): SqlLanguage {
  const id = driver?.id ?? "";
  let language = languages.get(id);
  if (!language) {
    language = createSqlLanguage(driver?.syntax ?? STANDARD);
    languages.set(id, language);
  }
  return language;
}

export function createSqlLanguage(syntax: SQLSyntax): SqlLanguage {
  const keywords = [...(syntax.keywords ?? []), ...(syntax.reservedWords ?? [])];
  const reserved = new Set<string>(syntax.reservedWords ?? []);
  // In the lexer a later list wins, so LEFT the function would hide LEFT JOIN.
  const taken = new Set(keywords);
  const types = lowerExcept(syntax.types, taken);
  const functions = lowerExcept(syntax.functions, new Set([...taken, ...types]));
  const bare = syntax.foldsIdentifiers ? /^[a-z_][a-z0-9_]*$/ : /^[A-Za-z_][A-Za-z0-9_]*$/;
  const quote = (name: string, q = syntax.identifierQuotes[0]) => q + name.split(q).join(q + q) + q;
  return {
    syntax,
    reserved,
    quote,
    ident: (name) => (bare.test(name) && !reserved.has(name.toLowerCase()) ? name : quote(name)),
    dialect: SQLDialect.define({
      keywords: keywords.join(" "),
      types: types.join(" "),
      builtin: functions.join(" "),
      identifierQuotes: syntax.identifierQuotes,
      backslashEscapes: syntax.backslashEscapes,
      doubleQuotedStrings: syntax.doubleQuotedStrings,
      doubleDollarQuotedStrings: syntax.dollarQuotedStrings,
      hashComments: syntax.hashComments,
      spaceAfterDashes: syntax.spaceAfterDashes,
      operatorChars: syntax.operatorChars,
      specialVar: syntax.variablePrefixes,
    }),
  };
}

function lowerExcept(list: string[] | null | undefined, skip: ReadonlySet<string>): string[] {
  return (list ?? []).map((w) => w.toLowerCase()).filter((w) => !skip.has(w));
}
