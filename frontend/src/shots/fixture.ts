import type { TableInfo } from "../../bindings/lotustab/internal/core/driver/models";
import data from "./fixture.json";

export const PROFILE_ID = "example";
export const PROFILE_NAME = "LotusTab example";
export const DEMO_DATABASE = "lotustab";

/** Made-up MySQL connection for import shots: unpinned, so other shots don't show it. */
export const MYSQL_PROFILE_ID = "example-mysql";
export const MYSQL_PROFILE_NAME = "Shop (MySQL)";
export const MYSQL_DATABASES = ["analytics", "shop"];

export type FixtureTable = {
  schema: string;
  name: string;
  type: string;
};

export type Fixture = {
  databases: string[];
  tables: Record<string, FixtureTable[]>;
  products: {
    columns: { name: string; type: string }[];
    rows: (string | number | boolean | null)[][];
    total: number;
  };
};

export const fixture = data as Fixture;

export function tablesFor(database: string): TableInfo[] {
  return (fixture.tables[database] ?? []).map((table) => ({
    database,
    schema: table.schema,
    name: table.name,
    type: table.type,
  }));
}
