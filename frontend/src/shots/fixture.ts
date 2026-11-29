import type { TableInfo } from "../../bindings/lotustab/internal/core/driver/models";
import data from "./fixture.json";

export const PROFILE_ID = "example";
export const PROFILE_NAME = "LotusTab example";
export const DEMO_DATABASE = "lotustab";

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
