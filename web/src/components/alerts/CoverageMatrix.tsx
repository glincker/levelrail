import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { BellRingGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { LoadError } from '@/components/LoadError'
import { SkeletonTile } from '@/components/kit/Skeleton'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { NativeSelect } from '@/components/ui/native-select'
import { useRootAnswer } from '../../hooks/useIsRoot'
import {
  useAlertCoverage,
  useEnableCoverage,
  type AlertCoverage,
  type AlertCoverageCell,
  type AlertCoverageRow,
} from '../../queries/alertCoverage'
import { useNotificationChannelsOptional } from '../../queries/notificationChannels'

const isGap = (row: AlertCoverageRow) =>
  row.cells.some((c) => c.state === 'silent' || c.state === 'off')

function Cell({
  row,
  cell,
  channelId,
  root,
  onEnable,
  busy,
}: {
  row: AlertCoverageRow
  cell: AlertCoverageCell
  channelId: string
  root: boolean
  onEnable: () => void
  busy: boolean
}) {
  const { t } = useTranslation('alertCoverage')
  if (cell.state === 'na') {
    return (
      <span className="text-xs text-muted-foreground">
        {t(`reason.${cell.reason ?? 'unsupported'}`)}
      </span>
    )
  }
  if (cell.state === 'covered') {
    return <Badge variant="outline">{t('state.covered')}</Badge>
  }
  // Database alerts are built in and shared, so only root can switch them on.
  const canEnable = row.type === 'app' || (root && !!cell.default_rule_id)
  return (
    <div className="flex flex-wrap items-center gap-1.5 whitespace-nowrap">
      <Badge variant="destructive">{t(`state.${cell.state}`)}</Badge>
      {cell.reason === 'defaults_off' && row.type === 'database' ? (
        <span className="text-xs text-muted-foreground">
          {t('reason.defaults_off')}
        </span>
      ) : null}
      {canEnable ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={!channelId || busy}
          aria-label={t('enableFor', {
            name: row.name,
            failure: t(`failure.${cell.failure}`),
          })}
          onClick={onEnable}
        >
          {t('enable')}
        </Button>
      ) : null}
    </div>
  )
}

function Grid({ coverage }: { coverage: AlertCoverage }) {
  const { t } = useTranslation('alertCoverage')
  const channels = useNotificationChannelsOptional()
  const enable = useEnableCoverage()
  const root = useRootAnswer().root === true
  const [chosen, setChosen] = useState('')
  const [onlyGaps, setOnlyGaps] = useState(false)
  const list = channels.data ?? []
  const channelId = chosen || (list[0]?.id ?? '')
  const rows = onlyGaps ? coverage.rows.filter(isGap) : coverage.rows
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-3">
        <p className="text-sm font-medium" role="status">
          {coverage.silent + coverage.off === 0
            ? t('allCovered')
            : t('gaps', { silent: coverage.silent, off: coverage.off })}
        </p>
        <Button
          type="button"
          size="sm"
          variant={onlyGaps ? 'secondary' : 'outline'}
          aria-pressed={onlyGaps}
          onClick={() => {
            setOnlyGaps(!onlyGaps)
          }}
        >
          {t('onlyGaps')}
        </Button>
        {list.length > 0 ? (
          <label className="flex items-center gap-2 text-sm">
            {t('sendTo')}
            <NativeSelect
              value={channelId}
              onChange={(e) => {
                setChosen(e.target.value)
              }}
            >
              {list.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </NativeSelect>
          </label>
        ) : channels.isPending ? null : (
          <Link
            to="/settings/notification-channels"
            className="text-sm underline underline-offset-4"
          >
            {t('addChannel')}
          </Link>
        )}
      </div>
      {enable.isError ? <ApiErrorAlert error={enable.error} /> : null}
      <div className="overflow-x-auto rounded-xl border border-border">
        <table className="w-full text-left text-sm">
          <thead className="text-xs text-muted-foreground">
            <tr className="border-b border-border">
              <th scope="col" className="px-3 py-2 font-medium">
                {t('resource')}
              </th>
              {coverage.failures.map((f) => (
                <th key={f} scope="col" className="px-3 py-2 font-medium">
                  {t(`failure.${f}`)}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => (
              <tr
                key={`${row.type}:${row.name}`}
                className="border-b border-border align-top last:border-b-0"
              >
                <th scope="row" className="px-3 py-2 font-medium">
                  <Link
                    to={
                      row.type === 'app'
                        ? '/apps/$name/alerts'
                        : '/databases/$name/overview'
                    }
                    params={{ name: row.name }}
                    className="underline-offset-2 hover:underline"
                  >
                    {row.name}
                  </Link>
                  <span className="block text-xs font-normal text-muted-foreground">
                    {t(`type.${row.type}`)}
                  </span>
                </th>
                {row.cells.map((cell) => (
                  <td key={cell.failure} className="px-3 py-2">
                    <Cell
                      row={row}
                      cell={cell}
                      channelId={channelId}
                      root={root}
                      busy={enable.isPending}
                      onEnable={() => {
                        enable.mutate({ row, cell, channelId })
                      }}
                    />
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="text-xs text-muted-foreground">{t('note')}</p>
    </div>
  )
}

/** CoverageMatrix answers "will I hear about it" for every app and database. */
export function CoverageMatrix() {
  const { t } = useTranslation('alertCoverage')
  const query = useAlertCoverage()
  return (
    <section
      aria-labelledby="alert-coverage-title"
      className="space-y-3 rounded-xl border border-border bg-card p-4"
    >
      <div className="flex items-start gap-2">
        <BellRingGlassIcon className="mt-0.5 size-5" aria-hidden="true" />
        <div>
          <h2 id="alert-coverage-title" className="text-sm font-semibold">
            {t('title')}
          </h2>
          <p className="text-sm text-muted-foreground">{t('description')}</p>
        </div>
      </div>
      {query.isPending ? (
        <div role="status" aria-busy="true" aria-label={t('loading')}>
          <SkeletonTile className="h-32" />
        </div>
      ) : query.isError ? (
        <LoadError
          title={t('loadFailed')}
          error={query.error}
          onRetry={() => void query.refetch()}
        />
      ) : query.data.rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('empty')}</p>
      ) : (
        <Grid coverage={query.data} />
      )}
    </section>
  )
}

// ref: 456825b31d1b
