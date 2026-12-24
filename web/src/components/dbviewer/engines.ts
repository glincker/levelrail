export const SQL_ENGINES = new Set([
  'postgres',
  'mysql',
  'mariadb',
  'clickhouse',
])
// The server refuses every write for these, so the UI offers none.
export const READ_ONLY_ENGINES = new Set(['clickhouse'])
// The others cannot stop a change that runs too long, so the server refuses to schedule one.
export const SCHEDULED_WRITE_ENGINES = new Set(['postgres', 'mariadb'])
export const KV_ENGINES = new Set(['redis', 'keydb', 'dragonfly', 'valkey'])
export const DOCUMENT_ENGINES = new Set(['mongodb', 'documentdb'])
export const TABLE_ENGINES = new Set(['dynamodb'])
// No browser: the explorer shows live counts from the engine's own API.
export const STATS_ENGINES = new Set([
  'meilisearch',
  'qdrant',
  'typesense',
  'memcached',
])

export function hasExplorer(engine: string): boolean {
  return [
    SQL_ENGINES,
    KV_ENGINES,
    DOCUMENT_ENGINES,
    TABLE_ENGINES,
    STATS_ENGINES,
  ].some((set) => set.has(engine))
}
