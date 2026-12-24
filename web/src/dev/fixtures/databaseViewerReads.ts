// Demo rows for the query console and explorer; without them an empty body crashes the result grid.
import type {
  DbQueryResponse,
  DbSchemaResponse,
  DbStructure,
  ExplorerCapabilities,
  ExplorerCapabilityName,
} from '../../types/databaseViewer'

const COLUMNS = ['id', 'email', 'created_at']
const ROWS = [
  ['1', 'ada@example.com', '2026-01-04 09:12:00'],
  ['2', 'linus@example.com', '2026-02-11 17:40:00'],
  ['3', null, '2026-03-02 08:05:00'],
]

export function demoQueryResult(mode: 'read' | 'explain'): DbQueryResponse {
  return {
    columns: COLUMNS,
    rows: ROWS,
    row_count: ROWS.length,
    truncated: false,
    duration_ms: 4,
    mode,
    kind: 'select',
    fingerprint: 'demo',
  }
}

const SCHEMA: DbSchemaResponse = {
  engine: 'postgres',
  checked_at: '2026-01-04T09:12:00Z',
  schemas: [
    {
      name: 'public',
      tables: [
        {
          name: 'users',
          kind: 'table',
          row_estimate: ROWS.length,
          size_bytes: 16384,
          columns: COLUMNS.map((name) => ({
            name,
            type: 'text',
            nullable: name !== 'id',
            primary_key: name === 'id',
          })),
          indexes: [],
        },
      ],
    },
  ],
  table_limit: 500,
  truncated: false,
  limits: { max_rows: 500, max_cell_bytes: 4096, timeout_ms: 15000 },
}

const TABLE = SCHEMA.schemas[0]?.tables[0]

const STRUCTURE: DbStructure = {
  schema: 'public',
  name: 'users',
  kind: 'table',
  row_estimate: ROWS.length,
  size_bytes: 16384,
  columns: TABLE?.columns ?? [],
  indexes: [],
  foreign_keys: [],
  referenced_by: [],
  ddl: 'CREATE TABLE public.users (id text PRIMARY KEY, email text, created_at text);',
}

const SUPPORTED: ExplorerCapabilityName[] = [
  'browse',
  'query',
  'write_query',
  'edit',
  'export',
  'explain',
  'schema_objects',
]
const UNSUPPORTED: ExplorerCapabilityName[] = [
  'import',
  'key_browse',
  'documents',
  'aggregation',
  'stats',
  'indexes',
  'users',
]

const CAPABILITIES = {
  engine: 'postgres',
  kind: 'sql',
  planned: false,
  external: false,
  capabilities: Object.fromEntries([
    ...SUPPORTED.map((n) => [n, { status: 'available' }]),
    ...UNSUPPORTED.map((n) => [n, { status: 'unsupported' }]),
  ]) as ExplorerCapabilities['capabilities'],
  limits: { max_bytes: 1048576, ...SCHEMA.limits },
} satisfies ExplorerCapabilities

export function databaseViewerRead(tail: string): unknown {
  switch (tail) {
    case 'schema':
      return SCHEMA
    case 'query-history':
    case 'saved-queries':
    case 'query-watches':
    case 'sql-schedules':
      return []
    case 'audit':
      return { items: [] }
    case 'tables/public/users/rows':
      return { ...demoQueryResult('read'), has_more: false }
    case 'tables/public/users/structure':
      return STRUCTURE
    case 'explorer/capabilities':
      return CAPABILITIES
    default:
      return undefined
  }
}
