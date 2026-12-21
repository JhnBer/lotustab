import { FieldType } from "../../bindings/lotustab/internal/core/driver/models";
import type {
  Column,
  DriverInfo,
  TableBrowseRequest,
  TableBrowseResult,
  TableInfo,
} from "../../bindings/lotustab/internal/core/driver/models";
import type { Profile } from "../../bindings/lotustab/internal/core/connection/models";
import type { AboutInfo, ConnectionsState } from "../../bindings/lotustab/internal/app/models";
import { isImportShot, shotById } from "./catalog";
import {
  DEMO_DATABASE,
  fixture,
  MYSQL_DATABASES,
  MYSQL_PROFILE_ID,
  MYSQL_PROFILE_NAME,
  PROFILE_ID,
  PROFILE_NAME,
  tablesFor,
} from "./fixture";
import {
  checkOutput,
  chooseExportPath,
  chooseImportFile,
  countTables,
  exportTables,
  importSQL,
  later,
  saveProfile,
} from "./videoBackend";
import type {
  BatchExportRequest,
  CountTablesRequest,
  ImportRequest,
  SaveProfileInput,
} from "../../bindings/lotustab/internal/app/models";

export type {
  AboutInfo,
  BatchExportRequest,
  ConnectionsState,
  CountTablesRequest,
  ExportPathResult,
  ExportResult,
  ExportTableRequest,
  ImportFile,
  ImportRequest,
  ImportResult,
  OutputStatus,
  SaveProfileInput,
  SaveResultItem,
  SaveResultSetsRequest,
  TableRowCount,
  UpdateCheckResult,
} from "../../bindings/lotustab/internal/app/models";
export type { Profile } from "../../bindings/lotustab/internal/core/connection/models";
export type {
  AlterTableRequest,
  ApplyEditsRequest,
  Column,
  ColumnDraft,
  ColumnInfo,
  ColumnOp,
  DriverInfo,
  Field,
  ImportError,
  QueryBatch,
  QueryResult,
  RowEdit,
  SQLSyntax,
  StatementResult,
  TableBrowseRequest,
  TableBrowseResult,
  TableFilter,
  TableInfo,
  TableRef,
  TableStructure,
} from "../../bindings/lotustab/internal/core/driver/models";
export { FieldType } from "../../bindings/lotustab/internal/core/driver/models";

type Cancelable<T> = Promise<T> & { cancel: () => void };

function ok<T>(value: T): Cancelable<T> {
  const promise = Promise.resolve(value) as Cancelable<T>;
  promise.cancel = () => {};
  return promise;
}

function service<T extends object>(impl: T): T {
  return new Proxy(impl, {
    get(target, prop, receiver) {
      if (typeof prop === "symbol" || prop in target) {
        return Reflect.get(target, prop, receiver);
      }
      return () => ok(null);
    },
  });
}

const profile: Profile = {
  id: PROFILE_ID,
  name: PROFILE_NAME,
  driverId: "postgres",
  params: {
    host: "localhost",
    port: "5432",
    user: "postgres",
    database: DEMO_DATABASE,
    sslmode: "prefer",
  },
  color: "blue",
  createdAt: "2026-01-15T12:00:00.000Z",
  updatedAt: "2026-01-15T12:00:00.000Z",
};

const postgres: DriverInfo = {
  id: "postgres",
  displayName: "PostgreSQL",
  columnTypes: null,
  importFormats: null,
  syntax: null,
  connectionSpec: [
    {
      key: "host",
      labelKey: "field.common.host",
      type: FieldType.FieldText,
      required: true,
      secret: false,
      default: "localhost",
      placeholder: "localhost",
      group: "host_port",
    },
    {
      key: "port",
      labelKey: "field.common.port",
      type: FieldType.FieldNumber,
      required: true,
      secret: false,
      default: "5432",
      placeholder: "5432",
      group: "host_port",
    },
    {
      key: "user",
      labelKey: "field.common.user",
      type: FieldType.FieldText,
      required: true,
      secret: false,
      placeholder: "postgres",
      group: "auth",
    },
    {
      key: "password",
      labelKey: "field.common.password",
      type: FieldType.FieldPassword,
      required: false,
      secret: true,
      placeholder: "stored in keychain",
      group: "auth",
    },
    {
      key: "database",
      labelKey: "field.common.database",
      type: FieldType.FieldText,
      required: false,
      secret: false,
      placeholder: "postgres",
      fetchable: true,
    },
    {
      key: "sslmode",
      labelKey: "driver.postgres.field.sslmode.label",
      type: FieldType.FieldSelect,
      required: false,
      secret: false,
      default: "prefer",
      options: [
        { labelKey: "driver.postgres.field.sslmode.option.disable", value: "disable" },
        { labelKey: "driver.postgres.field.sslmode.option.prefer", value: "prefer" },
        { labelKey: "driver.postgres.field.sslmode.option.require", value: "require" },
        { labelKey: "driver.postgres.field.sslmode.option.verify-full", value: "verify-full" },
      ],
    },
  ],
};

const mysqlProfile: Profile = {
  id: MYSQL_PROFILE_ID,
  name: MYSQL_PROFILE_NAME,
  driverId: "mysql",
  params: { host: "localhost", port: "3306", user: "shop", database: "shop" },
  color: "orange",
  createdAt: "2026-01-15T12:00:00.000Z",
  updatedAt: "2026-01-15T12:00:00.000Z",
};

/** Same fields as the Go drivers, so the connection form looks real in videos. */
function hostFields(defaultPort: string, userPlaceholder: string, userDefault?: string): DriverInfo["connectionSpec"] {
  return [
    {
      key: "host",
      labelKey: "field.common.host",
      type: FieldType.FieldText,
      required: true,
      secret: false,
      default: "localhost",
      placeholder: "localhost",
      group: "host_port",
    },
    {
      key: "port",
      labelKey: "field.common.port",
      type: FieldType.FieldNumber,
      required: true,
      secret: false,
      default: defaultPort,
      placeholder: defaultPort,
      group: "host_port",
    },
    {
      key: "user",
      labelKey: "field.common.user",
      type: FieldType.FieldText,
      required: true,
      secret: false,
      default: userDefault,
      placeholder: userPlaceholder,
      group: "auth",
    },
    {
      key: "password",
      labelKey: "field.common.password",
      type: FieldType.FieldPassword,
      required: false,
      secret: true,
      placeholder: "stored in keychain",
      group: "auth",
    },
  ];
}

const mysql: DriverInfo = {
  id: "mysql",
  displayName: "MySQL",
  columnTypes: null,
  importFormats: ["sql"],
  syntax: null,
  connectionSpec: [
    ...(hostFields("3306", "root") ?? []),
    {
      key: "database",
      labelKey: "field.common.database",
      type: FieldType.FieldText,
      required: false,
      secret: false,
      placeholder: "optional",
      fetchable: true,
    },
    {
      key: "tls",
      labelKey: "driver.mysql.field.tls.label",
      type: FieldType.FieldSelect,
      required: false,
      secret: false,
      default: "false",
      options: [
        { labelKey: "driver.mysql.field.tls.option.disabled", value: "false" },
        { labelKey: "driver.mysql.field.tls.option.enabled", value: "true" },
        { labelKey: "driver.mysql.field.tls.option.skip-verify", value: "skip-verify" },
      ],
    },
  ],
};

const clickhouse: DriverInfo = {
  id: "clickhouse",
  displayName: "ClickHouse",
  columnTypes: null,
  importFormats: null,
  syntax: null,
  connectionSpec: [
    ...(hostFields("9000", "default", "default") ?? []),
    {
      key: "database",
      labelKey: "field.common.database",
      type: FieldType.FieldText,
      required: false,
      secret: false,
      placeholder: "default",
      fetchable: true,
    },
    {
      key: "secure",
      labelKey: "driver.clickhouse.field.secure.label",
      type: FieldType.FieldCheckbox,
      required: false,
      secret: false,
      default: "false",
    },
  ],
};

/** Videos click through the app, so they get every driver and both connections pinned. */
const video = new URLSearchParams(window.location.search).get("video") === "1";

/** Only import shots see the MySQL profile, so other pictures stay unchanged. */
const withMysql =
  video || isImportShot(shotById(new URLSearchParams(window.location.search).get("shot") ?? ""));

const connectionsState: ConnectionsState = {
  profiles: withMysql ? [profile, mysqlProfile] : [profile],
  pinnedIds: video ? [PROFILE_ID, MYSQL_PROFILE_ID] : [],
  recentIds: [],
};

const about: AboutInfo = {
  version: "",
  goos: "",
  goarch: "",
  updatesEnabled: false,
  state: "",
  updateError: "",
};

function browseProducts(req: TableBrowseRequest): TableBrowseResult {
  const start = Math.max(0, req.offset || 0);
  const limit = req.limit > 0 ? req.limit : fixture.products.rows.length;
  const rows = fixture.products.rows.slice(start, start + limit);
  return {
    columns: fixture.products.columns as Column[],
    rows,
    rowsAffected: rows.length,
    durationMs: 6,
    truncated: false,
    total: fixture.products.total,
    primaryKey: ["id"],
  };
}

export const AboutService = service({
  Info: () => ok(about),
});

export const ColumnWidthsService = service({
  GetTableWidths: () => ok({}),
  SetTableColumnWidth: () => ok(undefined),
});

export const ConnectionsService = service({
  // A new object each time: videos add a connection, and the store must see the change.
  List: () => ok({ ...connectionsState, profiles: [...(connectionsState.profiles ?? [])] }),
  ConnectedIDs: () => ok(withMysql ? [PROFILE_ID, MYSQL_PROFILE_ID] : [PROFILE_ID]),
  Databases: (id: string) =>
    ok(id === MYSQL_PROFILE_ID ? [...MYSQL_DATABASES] : [...fixture.databases]),
  TouchRecent: () => ok(undefined),
  Save: (input: SaveProfileInput) => ok(saveProfile(connectionsState.profiles ?? [], input)),
  Test: () => later(900, undefined),
  FetchDatabases: () => later(600, ["app", "postgres"]),
});

export const DriversService = service({
  List: () => ok(video ? [postgres, mysql, clickhouse] : withMysql ? [postgres, mysql] : [postgres]),
});

export const ExportService = service({
  ChoosePath: () => chooseExportPath(),
  CheckOutput: () => checkOutput(),
  CountTables: (req: CountTablesRequest) => countTables(req, fixture.products.total),
  ExportTables: (req: BatchExportRequest) => exportTables(req, fixture.products.total),
});

export const ImportService = service({
  ChooseFile: () => chooseImportFile(),
  ImportSQL: (req: ImportRequest) => importSQL(req),
});

export const QueryService = service({
  ListTables: (_profileId: string, database: string) => ok(tablesFor(database) as TableInfo[]),
  SearchTables: (_profileId: string, database: string, query: string) => {
    const q = query.trim().toLowerCase();
    const tables = tablesFor(database).filter((table) => !q || table.name.toLowerCase().includes(q));
    return ok(tables);
  },
  BrowseTable: (_profileId: string, req: TableBrowseRequest) => {
    if (req.database === DEMO_DATABASE && req.schema === "public" && req.name === "products") {
      return ok(browseProducts(req));
    }
    return ok({
      columns: [],
      rows: [],
      rowsAffected: 0,
      durationMs: 0,
      truncated: false,
      total: 0,
      primaryKey: [],
    } satisfies TableBrowseResult);
  },
});

// No OS languages: the language hint toast must not appear in shots.
export const SystemService = service({
  PreferredLocales: () => ok([] as string[]),
});

export const TelemetryService = service({
  Report: (_locale: string) => ok(undefined),
});

export const WindowsService = service({
  TitleBarHeight: () => ok(0),
  TakeHandoff: () => ok(""),
});
