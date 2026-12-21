import assert from "node:assert/strict";
import { test } from "node:test";
import { CompletionContext, type Completion } from "@codemirror/autocomplete";
import { EditorState } from "@codemirror/state";
import type { ColumnInfo, SQLSyntax, TableInfo } from "@/lib/wails";
import { sqlCompletionSources, type SqlCatalog } from "./completion.ts";
import { createSqlLanguage } from "./dialect.ts";

const words = (list: string) => list.split(" ");

const postgres = createSqlLanguage({
  keywords: words("update insert delete set use database with recursive materialized over view key begin status"),
  reservedWords: words("select from where join left on as and group order by union user table into with in distinct not for do limit"),
  types: words("text integer"),
  functions: words("count left now"),
  caseSensitiveFunctions: false,
  identifierQuotes: '"',
  foldsIdentifiers: true,
  backslashEscapes: false,
  doubleQuotedStrings: false,
  dollarQuotedStrings: true,
  hashComments: false,
  spaceAfterDashes: false,
  operatorChars: "+-*/<>=~!@#%^&|`?",
  variablePrefixes: "",
  qualifier: "schema" as SQLSyntax["qualifier"],
  defaultSchema: "public",
});

const mysql = createSqlLanguage({
  ...postgres.syntax,
  functions: words("count toDate"),
  caseSensitiveFunctions: true,
  identifierQuotes: "`",
  foldsIdentifiers: false,
  doubleQuotedStrings: true,
  hashComments: true,
  operatorChars: "+-*/<>=",
  variablePrefixes: "@?",
  qualifier: "database" as SQLSyntax["qualifier"],
  defaultSchema: "",
});

type Schema = Record<string, Record<string, string[]>>;

/** Records requests, to check what the completion asks for. */
function fakeCatalog(schema: Schema, current: string) {
  const calls: string[] = [];
  const list = (database: string): TableInfo[] =>
    Object.keys(schema[database] ?? {}).map((name) => ({ database, schema: database, name, type: "table" }));
  const catalog: SqlCatalog = {
    currentDatabase: () => current,
    databases: async () => Object.keys(schema),
    tables: async (database = current) => {
      calls.push(`tables ${database}`);
      return list(database);
    },
    columns: async (table) => {
      calls.push(`columns ${table.schema}.${table.name}`);
      return schema[table.schema][table.name].map((name) => ({ name, type: "text", comment: "" }) as ColumnInfo);
    },
  };
  return { catalog, calls };
}

const shop: Schema = {
  public: { users: ["id", "email", "Full Name"], orders: ["id", "user_id", "status"], user: ["login"], _log: ["_id"] },
  audit: { events: ["at", "kind"] },
};

function pgCatalog() {
  const { catalog, calls } = fakeCatalog(shop, "public");
  // One PostgreSQL database holds all schemas.
  catalog.tables = async () =>
    Object.entries(shop).flatMap(([schema, tables]) =>
      Object.keys(tables).map((name) => ({ database: "app", schema, name, type: "table" })),
    );
  return { catalog, calls };
}

type Options = { words: Completion[]; names: Completion[]; from: number | undefined };

/** | marks the cursor. */
async function complete(language: typeof postgres, catalog: SqlCatalog, text: string, explicit = false): Promise<Options> {
  const pos = text.indexOf("|");
  const state = EditorState.create({ doc: text.replace("|", ""), extensions: [language.dialect] });
  const [wordSource, nameSource] = sqlCompletionSources(language, () => catalog);
  const request = () => new CompletionContext(state, pos, explicit);
  const words = await wordSource(request());
  const names = await nameSource(request());
  return { words: [...(words?.options ?? [])], names: [...(names?.options ?? [])], from: names?.from };
}

const labels = (options: Completion[]) => options.map((o) => o.label);
const insertOf = (options: Completion[], label: string) => options.find((o) => o.label === label)?.apply;
const pg = async (text: string, explicit = false) => complete(postgres, pgCatalog().catalog, text, explicit);

const USERS = ["id", "email", "Full Name"];

test("tables and schemas after FROM, without typing anything", async () => {
  const { names, words } = await pg("select * from |");
  assert.deepEqual(labels(names), ["users", "orders", "user", "_log", "events", "public", "audit"]);
  assert.deepEqual(words, []);
});

test("inserted names are quoted and qualified only when needed", async () => {
  const { names } = await pg("select * from |");
  assert.equal(insertOf(names, "users"), "users");
  assert.equal(insertOf(names, "user"), '"user"');
  assert.equal(insertOf(names, "_log"), "_log");
  assert.equal(insertOf(names, "events"), "audit.events");
  const columns = (await pg("select u.| from users u")).names;
  assert.equal(insertOf(columns, "Full Name"), '"Full Name"');
});

test("table positions", async () => {
  for (const text of [
    "select * from users u join |",
    "select * from users u, |",
    "update |",
    "insert into |",
    "select 1; delete from o|",
    "alter table |",
    "drop table if exists |",
    "select * from | where id = 1",
    "select * from us| order by id",
  ]) {
    assert.ok(labels((await pg(text)).names).includes("orders"), text);
  }
});

test("columns by alias, table name and qualified name", async () => {
  for (const text of [
    "select u.| from users u",
    "select u.em| from users as u",
    "select u.| from public.users u where u.id = 1",
    "select users.| from users",
    'select "u".| from "users" "u"',
    "select U.| from Users u",
    "select * from orders o left join users u on u.|",
    "select public.users.| from users",
    "select users.|",
  ]) {
    assert.deepEqual(labels((await pg(text)).names), USERS, text);
  }
});

test("bare columns come from every table of the statement", async () => {
  const { names } = await pg("select e| from users u join orders o on o.user_id = u.id");
  assert.deepEqual(labels(names), ["id", "email", "Full Name", "id", "user_id", "status", "u", "o"]);
  assert.equal(insertOf(names, "id"), "u.id");
  assert.equal(insertOf(names, "email"), "email");
});

test("columns in UPDATE, INSERT and DELETE", async () => {
  for (const text of ["update users set e|", "insert into users (e|", "insert into users (id, e|) values (1)", "delete from users where e|"]) {
    assert.ok(labels((await pg(text)).names).includes("email"), text);
  }
});

test("subqueries see their own tables first, then the outer ones", async () => {
  const { names } = await pg("select * from users u where exists (select 1 from orders o where s|)");
  assert.deepEqual(labels(names).slice(0, 3), ["id", "user_id", "status"]);
  assert.ok(labels(names).includes("email"));
  assert.ok((names[2].boost ?? 0) > (names.find((o) => o.label === "email")?.boost ?? 0));

  const outer = await pg("select e| from users where id in (select user_id from orders)");
  assert.ok(!labels(outer.names).includes("status"));
});

test("UNION parts and other statements do not mix", async () => {
  assert.ok(!labels((await pg("select e| from users union select id from orders")).names).includes("status"));
  assert.ok(!labels((await pg("select * from orders; select e| from users; select * from orders")).names).includes("status"));
});

test("an unclosed parenthesis does not hide FROM", async () => {
  assert.ok(labels((await pg("select count(e| from users")).names).includes("email"));
});

test("CTEs are offered as tables with their columns", async () => {
  assert.ok(labels((await pg("with recent (a, b) as (select 1) select * from |")).names).includes("recent"));
  assert.deepEqual(labels((await pg("with recent (a, b) as (select 1) select r.| from recent r")).names), ["a", "b"]);
});

test("names that start with an underscore are one word", async () => {
  const { names, from } = await pg("select _i| from _log");
  assert.deepEqual(labels(names), ["_id", "_log"]);
  assert.equal(from, 7);
});

test("inside quotes the whole name is replaced", async () => {
  const { names, from } = await pg('select * from "us|"');
  assert.equal(from, 14);
  assert.equal(insertOf(names, '"users"'), '"users"');
  assert.equal(insertOf(names, '"events"'), 'audit."events"');
});

test("nothing in strings, comments and numbers", async () => {
  for (const text of ["select 'us|' from users", "select 1 -- us|", "select /* us| */ 1", "select 12| from users", "select $$ us| $$"]) {
    const { names, words } = await pg(text, true);
    assert.deepEqual([...names, ...words], [], text);
  }
});

test("only keywords after a complete table name and at the start", async () => {
  for (const text of ["select * from users wh|", "select * from users u wh|", "sel|"]) {
    const { names, words } = await pg(text);
    assert.deepEqual(names, [], text);
    assert.ok(labels(words).includes("where"), text);
    assert.ok(!labels(words).includes("count"), text);
  }
});

test("UPDATE and FROM that do not name a table", async () => {
  for (const text of ["select * from users for update o|", "insert into users (id) values (1) on conflict do update set e|"]) {
    assert.ok(!labels((await pg(text)).names).includes("orders"), text);
  }
});

test("keywords follow the case of the typed text, case-sensitive functions do not", async () => {
  assert.ok(labels((await pg("select * from users where L|")).words).includes("LEFT"));
  assert.ok(labels((await pg("select c| from users")).words).includes("count"));
  const { catalog } = fakeCatalog({}, "");
  assert.ok(labels((await complete(mysql, catalog, "select T| from x")).words).includes("toDate"));
});

test("no popup on an empty word in an expression unless asked", async () => {
  assert.deepEqual((await pg("select | from users")).names, []);
  assert.ok(labels((await pg("select | from users", true)).names).includes("email"));
});

const server: Schema = { shop: { users: ["id", "email"] }, "my-db": { logs: ["at"] } };

test("without a current database: databases, then their tables and columns", async () => {
  const { catalog, calls } = fakeCatalog(server, "");
  const my = (text: string) => complete(mysql, catalog, text);
  const databases = (await my("select * from |")).names;
  assert.deepEqual(labels(databases), ["shop", "my-db"]);
  assert.equal(insertOf(databases, "my-db"), "`my-db`");
  assert.deepEqual(labels((await my("select * from shop.|")).names), ["users"]);
  assert.deepEqual(labels((await my("select * from `my-db`.|")).names), ["logs"]);
  assert.deepEqual(labels((await my("select u.| from shop.users u")).names), ["id", "email"]);
  assert.deepEqual(labels((await my("use |")).names), ["shop", "my-db"]);
  calls.length = 0;
  assert.deepEqual((await my("select * from nope.|")).names, []);
  assert.deepEqual(calls, []);
});

test("with a current database: only its tables, without a prefix", async () => {
  const { catalog, calls } = fakeCatalog(server, "shop");
  const { names } = await complete(mysql, catalog, "select * from |");
  assert.deepEqual(labels(names), ["users"]);
  assert.equal(insertOf(names, "users"), "users");
  assert.deepEqual(calls, ["tables shop"]);
  // Another database can still be named by hand.
  assert.deepEqual(labels((await complete(mysql, catalog, "select * from `my-db`.|")).names), ["logs"]);
});

test("no database chosen: tables of the connection's own database say where they are from", async () => {
  const my = fakeCatalog(server, "shop").catalog;
  my.currentDatabase = () => "";
  const users = (await complete(mysql, my, "select * from us|")).names.find((o) => o.label === "users");
  assert.equal(users?.detail, "shop");
  assert.equal(users?.apply, "shop.users");

  const { catalog } = pgCatalog();
  catalog.currentDatabase = () => "";
  const { names } = await complete(postgres, catalog, "select * from |");
  assert.equal(names.find((o) => o.label === "users")?.detail, "app");
  assert.equal(insertOf(names, "users"), "users");
  assert.equal(names.find((o) => o.label === "events")?.detail, "app.audit");
  assert.equal(insertOf(names, "events"), "audit.events");
});

test("columns are requested only for tables of the statement", async () => {
  const { catalog, calls } = pgCatalog();
  await complete(postgres, catalog, "select e| from users");
  assert.deepEqual(calls, ["columns public.users"]);
});

test("a failing catalog leaves keywords working", async (t) => {
  t.mock.method(console, "warn", () => {});
  const { catalog } = pgCatalog();
  catalog.tables = () => Promise.reject(new Error("connection lost"));
  const { names, words } = await complete(postgres, catalog, "select c| from users");
  assert.deepEqual(names, []);
  assert.ok(labels(words).includes("count"));
});
