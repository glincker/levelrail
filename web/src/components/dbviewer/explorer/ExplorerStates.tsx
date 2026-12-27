import { Suspense, lazy, useEffect, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  PlugGlassIcon,
  RefreshCwGlassIcon,
  SearchGlassIcon,
  SpreadsheetGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { CopyFailureDetail } from '@/components/attention/CopyFailureDetail'
import { Skeleton } from '@/components/ui/skeleton'
import { cn } from '@/lib/utils'
import { closeCopyRetry, openCopyRetry } from '../../../lib/copyRetry'
import { formatSize } from '../../../lib/format'
import type { ExplorerErrorInfo } from '../../../lib/explorerError'
import type { DataCopyInfo } from '../../../queries/databaseDataCopy'
import type { DbEvidence } from '../../../types/databaseViewer'
import { formatDateTime } from '@/lib/formatDate'
import { Summary } from '@/components/ui/summary'

const CopyRetryDialog = lazy(() =>
  import('../../dashboard/CopyRetryDialog').then((m) => ({
    default: m.CopyRetryDialog,
  })),
)

// Opens the copy form here: the source is prefilled, so only the password is typed again.
function CopyDataButton({ database }: { database: string }) {
  const { t } = useTranslation('migration')
  const [asked, setAsked] = useState(false)
  // The open request is global: drop it so another page does not pop the dialog later.
  useEffect(() => closeCopyRetry, [])
  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        writeAction
        onClick={() => {
          setAsked(true)
          openCopyRetry(database)
        }}
      >
        {t('data.copy')}
      </Button>
      {asked ? (
        <Suspense fallback={null}>
          <CopyRetryDialog />
        </Suspense>
      ) : null}
    </>
  )
}

const COPY_STATUS_TONE: Record<string, string> = {
  verified: 'text-tone-success',
  failed: 'text-tone-danger',
  copying: 'text-tone-warning',
}

function Panel({
  icon,
  title,
  tone = 'neutral',
  children,
}: {
  icon: React.ReactNode
  title: string
  tone?: 'neutral' | 'danger' | 'warning'
  children: React.ReactNode
}) {
  return (
    <div
      className={cn(
        'space-y-3 rounded-xl border p-6',
        tone === 'danger' && 'border-tone-danger-border bg-tone-danger-soft',
        tone === 'warning' && 'border-tone-warning-border bg-tone-warning-soft',
        tone === 'neutral' && 'border-border bg-card',
      )}
    >
      <div className="flex items-center gap-2">
        <span className="[&_svg]:size-6" aria-hidden="true">
          {icon}
        </span>
        <h2 className="text-(length:--glinr-type-size-section) leading-(--glinr-type-leading-section) font-(weight:--glinr-type-heading-weight)">
          {title}
        </h2>
      </div>
      {children}
    </div>
  )
}

const LOADING_TIMEOUT_MS =
  Number(import.meta.env.VITE_EXPLORER_LOADING_TIMEOUT_MS) || 20000

function StuckLinks({ databaseName }: { databaseName: string }) {
  const { t } = useTranslation('dbExplorerErrors')
  return (
    <div className="flex flex-wrap gap-3 text-sm">
      <Link
        to="/databases/$name/logs"
        params={{ name: databaseName }}
        className="text-primary hover:underline"
      >
        {t('logs')}
      </Link>
      <Link
        to="/databases/$name/overview"
        params={{ name: databaseName }}
        className="text-primary hover:underline"
      >
        {t('overview')}
      </Link>
    </div>
  )
}

// After the timeout the skeleton gives way to an honest stuck state, so a
// database that is not running never leaves the page loading forever.
export function ExplorerLoading({
  databaseName,
  onRetry,
}: {
  databaseName?: string
  onRetry?: () => void
}) {
  const { t } = useTranslation('databases')
  const { t: te } = useTranslation('dbExplorerErrors')
  const [stuck, setStuck] = useState(false)
  useEffect(() => {
    const id = window.setTimeout(() => setStuck(true), LOADING_TIMEOUT_MS)
    return () => window.clearTimeout(id)
  }, [])
  if (stuck && databaseName) {
    return (
      <div role="alert">
        <Panel
          icon={<PlugGlassIcon size="1.4em" />}
          title={te('stuck.title')}
          tone="warning"
        >
          <p className="text-sm">{te('stuck.body')}</p>
          {onRetry ? (
            <Button type="button" size="sm" onClick={onRetry}>
              <RefreshCwGlassIcon className="size-5" aria-hidden="true" />
              {te('retry')}
            </Button>
          ) : null}
          <StuckLinks databaseName={databaseName} />
        </Panel>
      </div>
    )
  }
  return (
    <div className="space-y-2" role="status" aria-live="polite">
      <Skeleton className="h-24 w-full @md:h-40" />
      <p className="text-xs text-muted-foreground">
        {t('viewer.states.loading')}
      </p>
    </div>
  )
}

export function ExplorerReadError({
  info,
  onRetry,
  retrying,
  databaseName,
}: {
  databaseName?: string
  info: ExplorerErrorInfo
  onRetry: () => void
  retrying: boolean
}) {
  const { t } = useTranslation('databases')
  return (
    <div role="alert">
      <Panel
        icon={<PlugGlassIcon size="1.4em" />}
        title={t('viewer.states.errorTitle')}
        tone="danger"
      >
        <p className="text-sm">{t(`viewer.states.reason.${info.reason}`)}</p>
        <p className="text-sm text-muted-foreground">
          {t('viewer.states.errorNote')}
        </p>
        <div className="flex flex-wrap items-center gap-3">
          <Button type="button" size="sm" disabled={retrying} onClick={onRetry}>
            <RefreshCwGlassIcon className="size-5" aria-hidden="true" />
            {t('viewer.states.retry')}
          </Button>
        </div>
        {databaseName ? <StuckLinks databaseName={databaseName} /> : null}
        <details className="text-xs">
          <Summary className="text-muted-foreground">
            {t('viewer.states.details')}
          </Summary>
          <pre className="mt-2 max-h-48 overflow-auto whitespace-pre-wrap break-all rounded-md bg-muted p-2 font-mono">
            {info.raw}
          </pre>
        </details>
      </Panel>
    </div>
  )
}

function CopyBlock({ copy }: { copy: DataCopyInfo }) {
  const { t } = useTranslation('databases')
  return (
    <div className="space-y-1 rounded-lg border border-border bg-background p-3 text-sm">
      <p>{t('viewer.states.migrationTarget')}</p>
      <p>
        {t('viewer.states.copyStatus')}{' '}
        <span className={cn('font-medium', COPY_STATUS_TONE[copy.status])}>
          {t(`viewer.states.copy.${copy.status}`)}
        </span>
      </p>
      {copy.failure ? (
        <>
          <p className="text-xs text-muted-foreground">
            {copy.failure.summary}
          </p>
          <CopyFailureDetail
            hint={copy.failure.hint}
            technical={copy.failure.technical}
          />
        </>
      ) : copy.reason ? (
        <p className="text-xs text-muted-foreground">{copy.reason}</p>
      ) : null}
      {copy.status === 'failed' || copy.status === 'pending' ? (
        <CopyDataButton database={copy.database} />
      ) : null}
      <p className="text-xs text-muted-foreground">
        <Link
          to="/migrate"
          search={{ from: 'databases' }}
          className="text-primary hover:underline"
        >
          {t('viewer.states.openMigrationHub')}
        </Link>
      </p>
    </div>
  )
}

export function ExplorerEmpty({
  databaseName,
  evidence,
  checkedAt,
  copy,
}: {
  databaseName: string
  evidence?: DbEvidence
  checkedAt?: string
  copy?: DataCopyInfo | null
}) {
  const { t } = useTranslation('databases')
  const isTarget =
    copy !== undefined &&
    copy !== null &&
    ['copying', 'verified', 'failed'].includes(copy.status)
  const verifiedButEmpty = isTarget && copy.status === 'verified'
  const contradiction = evidence !== undefined && evidence.user_tables > 0
  const hasWarning = verifiedButEmpty || contradiction
  const sizeKnown = evidence !== undefined
  return (
    <Panel
      icon={
        hasWarning ? (
          <CircleAlertGlassIcon className="text-tone-danger" size="1.4em" />
        ) : (
          <SpreadsheetGlassIcon size="1.4em" />
        )
      }
      title={
        isTarget || hasWarning
          ? t('viewer.states.emptyVerifyTitle')
          : t('viewer.states.emptyTitle')
      }
      tone={hasWarning ? 'warning' : 'neutral'}
    >
      {isTarget ? (
        <CopyBlock copy={copy} />
      ) : (
        <p className="text-sm text-muted-foreground">
          {t('viewer.states.emptyBody')}
        </p>
      )}
      {verifiedButEmpty ? (
        <p className="text-sm font-medium text-tone-warning" role="alert">
          {t('viewer.states.verifiedEmpty')}
        </p>
      ) : null}
      {contradiction ? (
        <p className="text-sm font-medium text-tone-warning" role="alert">
          {t('viewer.states.contradiction', { count: evidence.user_tables })}
        </p>
      ) : null}
      <dl className="grid gap-x-6 gap-y-1 text-sm sm:grid-cols-2">
        <dt className="text-muted-foreground">
          {t('viewer.states.evidence.size')}
        </dt>
        <dd className="tabular-nums">
          {sizeKnown ? formatSize(evidence.database_size_bytes) : '-'}
        </dd>
        <dt className="text-muted-foreground">
          {t('viewer.states.evidence.schemas')}
        </dt>
        <dd className="tabular-nums">
          {sizeKnown ? evidence.schemas_scanned : '-'}
        </dd>
        <dt className="text-muted-foreground">
          {t('viewer.states.evidence.tables')}
        </dt>
        <dd className="tabular-nums">
          {sizeKnown ? evidence.user_tables : '-'}
        </dd>
        <dt className="text-muted-foreground">
          {t('viewer.states.evidence.excluded')}
        </dt>
        <dd className="font-mono text-xs">
          {sizeKnown ? evidence.excluded_schemas.join(', ') : '-'}
        </dd>
        <dt className="text-muted-foreground">
          {t('viewer.states.evidence.checked')}
        </dt>
        <dd>{checkedAt ? formatDateTime(new Date(checkedAt)) : '-'}</dd>
      </dl>
      {!sizeKnown ? (
        <p className="text-xs text-muted-foreground">
          {t('viewer.states.evidence.unavailable')}
        </p>
      ) : null}
      {isTarget ? null : (
        <Link
          to="/databases/$name/console"
          params={{ name: databaseName }}
          className="inline-flex items-center gap-1.5 text-sm font-medium text-primary hover:underline"
        >
          <TerminalGlassIcon className="size-5" aria-hidden="true" />
          {t('viewer.states.openConsole')}
        </Link>
      )}
    </Panel>
  )
}

export function ExplorerNoMatches({
  query,
  onClear,
}: {
  query: string
  onClear: () => void
}) {
  const { t } = useTranslation('databases')
  return (
    <div className="space-y-2 p-4 text-center">
      <SearchGlassIcon
        className="mx-auto size-6 text-muted-foreground"
        aria-hidden="true"
      />
      <p className="text-sm">{t('viewer.states.noMatches', { query })}</p>
      <p className="text-xs text-muted-foreground">
        {t('viewer.states.noMatchesNote')}
      </p>
      <Button type="button" size="sm" variant="outline" onClick={onClear}>
        {t('viewer.states.clearSearch')}
      </Button>
    </div>
  )
}
