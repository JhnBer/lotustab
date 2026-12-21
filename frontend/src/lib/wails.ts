import {
  ConnectionsService as Connections,
  ExportService as Exports,
  ImportService as Imports,
  QueryService as Queries,
} from "../../bindings/lotustab/internal/app";
import { guardHostKey } from "./hostKey";

export {
  AboutService,
  ColumnWidthsService,
  DriversService,
  SystemService,
  TelemetryService,
  WindowsService,
} from "../../bindings/lotustab/internal/app";

// Every call that can open an SSH tunnel is guarded against a changed host key.
const safe = { retry: true };
// Writes are not repeated: the user runs them again after accepting the key.
const once = { retry: false };

export const ConnectionsService = {
  ...Connections,
  Test: guardHostKey(Connections.Test, safe),
  FetchDatabases: guardHostKey(Connections.FetchDatabases, safe),
  Connect: guardHostKey(Connections.Connect, safe),
  Databases: guardHostKey(Connections.Databases, safe),
};

export const QueryService = {
  ...Queries,
  ListTables: guardHostKey(Queries.ListTables, safe),
  SearchTables: guardHostKey(Queries.SearchTables, safe),
  BrowseTable: guardHostKey(Queries.BrowseTable, safe),
  DescribeTable: guardHostKey(Queries.DescribeTable, safe),
  Execute: guardHostKey(Queries.Execute, once),
  ApplyEdits: guardHostKey(Queries.ApplyEdits, once),
  AlterTable: guardHostKey(Queries.AlterTable, once),
  DropTable: guardHostKey(Queries.DropTable, once),
};

export const ExportService = {
  ...Exports,
  CountRows: guardHostKey(Exports.CountRows, safe),
  CountTables: guardHostKey(Exports.CountTables, safe),
  ExportTable: guardHostKey(Exports.ExportTable, once),
  ExportTables: guardHostKey(Exports.ExportTables, once),
};

export const ImportService = {
  ...Imports,
  ImportSQL: guardHostKey(Imports.ImportSQL, once),
};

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
