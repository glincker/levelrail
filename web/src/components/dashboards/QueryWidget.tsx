import { useQuery } from '@tanstack/react-query'
import { useDefaultChoice } from '../../hooks/useDefaultChoice'
import { useTranslation } from 'react-i18next'
import {
  Bar,
  BarChart,
  CartesianGrid,
  Line,
  LineChart,
  ResponsiveContainer,
  Tooltip,
  XAxis,
  YAxis,
} from 'recharts'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { apiRequest } from '@/lib/apiRequest'
import { chartSeries, chartTooltipStyle } from '@/lib/chartPalette'
import { useSavedQueries } from '@/queries/databaseViewer'
import { formatCount } from '@/lib/format'

interface QueryChart {
  name: string
  columns: string[]
  rows: (string | null)[][]
  truncated?: boolean
  ran_at: string
}

const CHARTS = ['line', 'bar', 'stat']

/** The first numeric column after the label is plotted; a stat shows the first row's last value. */
function points(data: QueryChart) {
  const last = data.columns.length - 1
  const value = data.columns.findIndex(
    (_, i) =>
      (i > 0 || last === 0) &&
      data.rows.some((r) => r[i] != null && !Number.isNaN(Number(r[i]))),
  )
  return value < 0
    ? null
    : data.rows.map((r) => ({
        label: last === 0 ? '' : (r[0] ?? ''),
        value: r[value] == null ? null : Number(r[value]),
      }))
}

export function QueryWidget({
  database,
  queryId,
  chart,
}: {
  database: string
  queryId: string
  chart: string
}) {
  const { t } = useTranslation('queryChart')
  const result = useQuery({
    queryKey: ['query-chart', database, queryId],
    queryFn: () =>
      apiRequest<QueryChart>(
        `/api/v1/databases/${encodeURIComponent(database)}/saved-queries/${encodeURIComponent(queryId)}/chart`,
        { method: 'GET', fallbackMessage: t('failed') },
      ),
    refetchInterval: 60_000,
    retry: false,
  })
  if (result.error) {
    return (
      <p className="text-sm break-words text-destructive">
        {result.error.message}
      </p>
    )
  }
  if (!result.data) {
    return <p className="text-sm text-muted-foreground">{t('loading')}</p>
  }
  const data = points(result.data)
  if (!data || data.length === 0) {
    return <p className="text-sm text-muted-foreground">{t('noNumbers')}</p>
  }
  if (chart === 'stat') {
    return (
      <p className="text-3xl font-semibold tabular-nums">
        {data[0]?.value != null ? formatCount(data[0].value) : '-'}
      </p>
    )
  }
  const axes = (
    <>
      <CartesianGrid strokeDasharray="3 3" vertical={false} opacity={0.3} />
      <XAxis dataKey="label" tick={{ fontSize: 11 }} />
      <YAxis tick={{ fontSize: 11 }} width={48} />
      <Tooltip contentStyle={chartTooltipStyle} />
    </>
  )
  return (
    <div
      className="h-48 w-full"
      role="img"
      aria-label={`${result.data.name}: ${data.map((p) => `${p.label} ${p.value ?? '-'}`).join(', ')}`}
    >
      <ResponsiveContainer width="100%" height="100%">
        {chart === 'bar' ? (
          <BarChart data={data}>
            {axes}
            <Bar
              dataKey="value"
              fill={chartSeries[0]}
              isAnimationActive={false}
            />
          </BarChart>
        ) : (
          <LineChart data={data}>
            {axes}
            <Line
              dataKey="value"
              stroke={chartSeries[0]}
              dot={false}
              isAnimationActive={false}
            />
          </LineChart>
        )}
      </ResponsiveContainer>
    </div>
  )
}

/** The saved query and chart style pickers of the add widget dialog. */
export function QueryWidgetFields({
  database,
  queryId,
  chart,
  onQuery,
  onChart,
}: {
  database: string
  queryId: string
  chart: string
  onQuery: (id: string) => void
  onChart: (chart: string) => void
}) {
  const { t } = useTranslation('queryChart')
  const saved = useSavedQueries(database).data ?? []
  useDefaultChoice('widgetQuery', saved, queryId, onQuery)
  return (
    <>
      <div className="space-y-1.5">
        <Label htmlFor="widget-saved-query">{t('savedQuery')}</Label>
        <Select<string>
          value={queryId}
          onValueChange={(v: string | null) => {
            if (v) onQuery(v)
          }}
        >
          <SelectTrigger id="widget-saved-query" className="w-full">
            <SelectValue placeholder={t('savedQuery')}>
              {saved.find((q) => q.id === queryId)?.name}
            </SelectValue>
          </SelectTrigger>
          <SelectContent>
            {saved.map((q) => (
              <SelectItem key={q.id} value={q.id}>
                {q.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        {saved.length === 0 ? (
          <p className="text-xs text-muted-foreground">{t('noSaved')}</p>
        ) : null}
      </div>
      <div className="space-y-1.5">
        <Label htmlFor="widget-chart">{t('chart')}</Label>
        <Select<string>
          value={chart}
          onValueChange={(v: string | null) => {
            if (v) onChart(v)
          }}
        >
          <SelectTrigger id="widget-chart" className="w-full">
            <SelectValue>{t(`style.${chart}`)}</SelectValue>
          </SelectTrigger>
          <SelectContent>
            {CHARTS.map((c) => (
              <SelectItem key={c} value={c}>
                {t(`style.${c}`)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
    </>
  )
}

// ref: 9c2a4cc723f4
