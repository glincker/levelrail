import {
  lazy,
  Suspense,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import {
  useDatabaseSchema,
  useDatabaseTableStructure,
} from '../../queries/databaseViewer'
import { formatSize } from '../../lib/format'
import { dialectOf, selectStatement } from '../../lib/explorerData'
import {
  formatRowEstimate,
  readLastTable,
  tableKey,
  writeLastTable,
} from '../../lib/explorerTree'
import type { DbSchemaNode, DbTable } from '../../types/databaseViewer'
import { useDatabaseDataCopy } from '../../queries/databaseDataCopy'
import { classifyExplorerError } from '../../lib/explorerError'
import {
  ExplorerEmpty,
  ExplorerLoading,
  ExplorerReadError,
} from './explorer/ExplorerStates'
import { StructureView } from './explorer/StructureView'
import { PickedSummary, TableTree } from './explorer/TableTree'
import { useMediaQuery } from '../../hooks/useMediaQuery'
import { BELOW_LG_QUERY } from '../../lib/explorerTree'
import { TableDataView } from './TableDataView'
import type { RowEditState } from '../../queries/databaseRowEdit'
import { Button } from '@/components/ui/button'
import { DatabaseDownloadLink } from '../databases/DatabaseDownloadLink'
import { cn } from '@/lib/utils'

const RestoreTableDialog = lazy(() =>
  import('./RestoreTableDialog').then((m) => ({
    default: m.RestoreTableDialog,
  })),
)
const SchemaMap = lazy(() => import('./explorer/SchemaMap'))

const CONSOLE_PREVIEW_LIMIT = 100
const ROW_EDIT_ENGINES = ['postgres', 'mysql', 'mariadb']

interface Selected {
  schema: string
  table: string
}

function findTable(
  schemas: DbSchemaNode[] | undefined,
  sel: Selected | null,
): DbTable | undefined {
  if (!sel) return undefined
  return schemas
    ?.find((s) => s.name === sel.schema)
    ?.tables.find((tb) => tb.name === sel.table)
}

function parseKey(
  schemas: DbSchemaNode[],
  key: string | null,
): Selected | null {
  if (!key) return null
  for (const s of schemas) {
    for (const tb of s.tables) {
      if (tableKey(s.name, tb.name) === key) {
        return { schema: s.name, table: tb.name }
      }
    }
  }
  return null
}

// Schema browser plus table viewer for Postgres, MySQL, and MariaDB. The
// schema call returns an outline only; columns, keys and DDL load when a
// table is opened.
export function SchemaExplorer({ databaseName }: { databaseName: string }) {
  const { t } = useTranslation('databases')
  const { t: tStrip } = useTranslation('dbExplorerStrip')
  const { t: ti } = useTranslation('databaseInsights')
  // The table to prefill, '' to type one, null when closed.
  const [restoring, setRestoring] = useState<string | null>(null)
  const navigate = useNavigate()
  const { data, isLoading, error, refetch, isFetching } = useDatabaseSchema(
    databaseName,
    true,
  )
  const copy = useDatabaseDataCopy(databaseName)
  const [picked, setPicked] = useState<Selected | null>(null)
  const [tab, setTab] = useState('data')
  // Kept per table here, so undo survives a look at another table or tab.
  const [edits, setEdits] = useState<Record<string, RowEditState>>({})
  const [mode, setMode] = useState<'list' | 'diagram'>('list')
  const compact = useMediaQuery(BELOW_LG_QUERY)
  const [listOpen, setListOpen] = useState(false)
  const [picks, setPicks] = useState(0)
  const headingRef = useRef<HTMLHeadingElement>(null)
  const listRef = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (picks > 0) headingRef.current?.focus()
  }, [picks])
  useEffect(() => {
    if (listOpen) listRef.current?.focus()
  }, [listOpen])

  const selected = useMemo((): Selected | null => {
    if (picked) return picked
    if (!data) return null
    const last = parseKey(data.schemas, readLastTable(databaseName))
    if (last) return last
    const first = data.schemas[0]
    const firstTable = first?.tables[0]
    return first && firstTable
      ? { schema: first.name, table: firstTable.name }
      : null
  }, [picked, data, databaseName])

  const table = useMemo(
    () => findTable(data?.schemas, selected),
    [data, selected],
  )
  const structure = useDatabaseTableStructure(
    databaseName,
    selected?.schema ?? '',
    selected?.table ?? '',
    selected !== null && table !== undefined,
  )

  function open(schema: string, name: string) {
    setPicked({ schema, table: name })
    setMode('list')
    writeLastTable(databaseName, tableKey(schema, name))
    setListOpen(false)
    if (compact) setPicks((n) => n + 1)
  }

  function openConsole() {
    if (!selected || !data) return
    void navigate({
      to: '/databases/$name/console',
      params: { name: databaseName },
      search: {
        sql: selectStatement(
          dialectOf(data.engine),
          selected.schema,
          selected.table,
          CONSOLE_PREVIEW_LIMIT,
        ),
      },
    })
  }

  // Every branch renders this second, so a schema refetch never unmounts a running restore.
  const restoreDialog =
    restoring === null ? null : (
      <Suspense fallback={null}>
        <RestoreTableDialog
          databaseName={databaseName}
          initialTable={restoring}
          onOpenTable={open}
          onClose={() => {
            setRestoring(null)
          }}
        />
      </Suspense>
    )
  const withDialog = (content: ReactNode) => (
    <>
      {content}
      {restoreDialog}
    </>
  )
  // A dropped table is in no list, so restoring also starts without one.
  const restoreAny =
    data?.engine === 'postgres' ? (
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          setRestoring('')
        }}
      >
        {tStrip('tableRestore.button')}
      </Button>
    ) : null

  if (isLoading)
    return withDialog(
      <ExplorerLoading
        databaseName={databaseName}
        onRetry={() => void refetch()}
      />,
    )
  if (error) {
    return withDialog(
      <ExplorerReadError
        databaseName={databaseName}
        info={classifyExplorerError(error)}
        retrying={isFetching}
        onRetry={() => {
          void refetch()
        }}
      />,
    )
  }
  if (!data) return withDialog(<ExplorerLoading />)
  if (data.schemas.length === 0) {
    return withDialog(
      <div className="space-y-3">
        {restoreAny}
        <ExplorerEmpty
          databaseName={databaseName}
          evidence={data.evidence}
          checkedAt={data.checked_at}
          copy={copy.data}
        />
      </div>,
    )
  }

  const modeToggle = (
    <div
      role="group"
      aria-label={t('viewer.schemaMap.viewMode')}
      className="flex w-fit gap-1"
    >
      {(['list', 'diagram'] as const).map((m) => (
        <Button
          key={m}
          type="button"
          size="sm"
          variant={mode === m ? 'default' : 'outline'}
          aria-pressed={mode === m}
          onClick={() => setMode(m)}
        >
          {t(`viewer.schemaMap.mode.${m}`)}
        </Button>
      ))}
    </div>
  )

  if (mode === 'diagram') {
    return withDialog(
      <div className="space-y-3">
        {modeToggle}
        <Suspense fallback={<ExplorerLoading />}>
          <SchemaMap databaseName={databaseName} onOpen={open} />
        </Suspense>
      </div>,
    )
  }

  return withDialog(
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        {modeToggle}
        <div className="flex flex-wrap gap-2">
          {(['markdown', 'mermaid'] as const).map((format) => (
            <DatabaseDownloadLink
              key={format}
              databaseName={databaseName}
              path={`/schema/export?format=${format}`}
              label={ti(`schema.${format}`)}
            />
          ))}
          {restoreAny}
        </div>
      </div>
      <div className="grid gap-4 lg:grid-cols-[20rem_minmax(0,1fr)]">
        {compact && selected && table && !listOpen ? (
          <PickedSummary
            name={`${selected.schema}.${table.name}`}
            onChange={() => {
              setListOpen(true)
            }}
          />
        ) : null}
        <div
          ref={listRef}
          tabIndex={-1}
          className={cn(
            'min-w-0 outline-none',
            compact && selected && table && !listOpen && 'hidden',
          )}
        >
          <TableTree
            schemas={data.schemas}
            selectedKey={
              selected ? tableKey(selected.schema, selected.table) : null
            }
            onSelect={open}
            onRefresh={() => {
              void refetch()
            }}
            refreshing={isFetching}
            truncatedAt={data.truncated ? data.table_limit : undefined}
          />
        </div>

        <section className="min-w-0">
          {selected && table ? (
            <div className="space-y-3">
              <div>
                <h2
                  ref={headingRef}
                  tabIndex={-1}
                  className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight)"
                >
                  {selected.schema}.{table.name}
                </h2>
                <p className="text-xs text-muted-foreground">
                  {table.kind}
                  {table.kind === 'table'
                    ? ` | ${t('viewer.explorer.estimate', {
                        count: table.row_estimate,
                        short: formatRowEstimate(table.row_estimate),
                      })} | ${formatSize(table.size_bytes)}`
                    : ''}
                </p>
              </div>
              <Tabs value={tab} onValueChange={setTab}>
                <TabsList>
                  <TabsTrigger value="data">
                    {t('viewer.explorer.tabData')}
                  </TabsTrigger>
                  <TabsTrigger value="structure">
                    {t('viewer.explorer.tabStructure')}
                  </TabsTrigger>
                </TabsList>
                <TabsContent value="data">
                  <TableDataView
                    key={tableKey(selected.schema, table.name)}
                    databaseName={databaseName}
                    engine={data.engine}
                    schema={selected.schema}
                    table={table.name}
                    columns={structure.data?.columns}
                    limits={data.limits}
                    edits={edits[tableKey(selected.schema, table.name)]}
                    onRestore={
                      data.engine === 'postgres' && !table.kind.includes('view')
                        ? () => {
                            setRestoring(`${selected.schema}.${table.name}`)
                          }
                        : undefined
                    }
                    onEditsChange={
                      table.kind === 'table' &&
                      ROW_EDIT_ENGINES.includes(data.engine)
                        ? (next) => {
                            setEdits((all) => ({
                              ...all,
                              [tableKey(selected.schema, table.name)]: next,
                            }))
                          }
                        : undefined
                    }
                  />
                </TabsContent>
                <TabsContent value="structure">
                  <StructureView
                    structure={structure.data}
                    loading={structure.isLoading}
                    error={structure.error}
                    onOpenTable={(schema, name) => {
                      open(schema, name)
                    }}
                    onOpenConsole={openConsole}
                  />
                </TabsContent>
              </Tabs>
            </div>
          ) : (
            <p className="rounded-lg border border-border bg-muted/30 px-4 py-4 text-center text-sm text-muted-foreground">
              {t('viewer.explorer.selectTable')}
            </p>
          )}
        </section>
      </div>
    </div>,
  )
}
