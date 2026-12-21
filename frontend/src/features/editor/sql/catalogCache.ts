import { isCanceled } from "@/lib/errors";
import { ConnectionsService, QueryService, type ColumnInfo, type TableInfo } from "@/lib/wails";
import type { SqlCatalog } from "./completion";

type ProfileCache = {
  entries: Map<string, Promise<unknown>>;
  /** Last queued request. */
  tail: Promise<unknown>;
};

const profiles = new Map<string, ProfileCache>();

/** Forget a profile's names: the schema may have changed, or it disconnected. */
export function invalidateCatalog(profileId: string) {
  profiles.delete(profileId);
}

/** True if running sql may add, remove or rename tables or columns. */
export function mayChangeSchema(sql: string): boolean {
  return /\b(create|alter|drop|rename|attach|detach|exchange)\b/i.test(sql);
}

/**
 * Requests of one profile run one at a time. The driver's pool holds only a few
 * connections, and completion must not take them from the user's queries.
 */
function load<T>(profileId: string, key: string, request: () => Promise<T[] | null>): Promise<T[]> {
  let cache = profiles.get(profileId);
  if (!cache) {
    cache = { entries: new Map(), tail: Promise.resolve() };
    profiles.set(profileId, cache);
  }
  const owner = cache;
  const known = owner.entries.get(key);
  if (known) {
    return known as Promise<T[]>;
  }
  const pending = owner.tail.then(async () => {
    // Invalidated while queued. After a disconnect the request would reconnect.
    if (profiles.get(profileId) !== owner) {
      return [];
    }
    return (await request()) ?? [];
  });
  owner.entries.set(key, pending);
  owner.tail = pending.catch((err) => {
    owner.entries.delete(key);
    // Disconnect cancels the running request: drop the queued ones too.
    if (isCanceled(err) && profiles.get(profileId) === owner) {
      profiles.delete(profileId);
    }
  });
  return pending;
}

/** The catalog of one query tab. Never opens a connection by itself. */
export function tabCatalog(profileId: string, database: () => string, isConnected: () => boolean): SqlCatalog {
  function names<T>(key: string[], request: () => Promise<T[] | null>): Promise<T[]> {
    return isConnected() ? load(profileId, JSON.stringify(key), request) : Promise.resolve([]);
  }
  return {
    currentDatabase: database,
    databases: () => names<string>(["databases"], () => ConnectionsService.Databases(profileId)),
    tables: (name = database()) =>
      names<TableInfo>(["tables", name], () => QueryService.ListTables(profileId, name)),
    columns: (table) =>
      names<ColumnInfo>(["columns", table.database ?? "", table.schema, table.name], async () => {
        const ref = { database: table.database ?? "", schema: table.schema, name: table.name };
        return (await QueryService.DescribeTable(profileId, ref))?.columns ?? [];
      }),
  };
}
