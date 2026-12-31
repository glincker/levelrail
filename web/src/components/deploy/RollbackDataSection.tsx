import { LoadError } from '@/components/LoadError'
import { lazy, Suspense, useEffect, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  InfoGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { RelativeTime } from '../kit'
import { appDetailQueryOptions } from '../../queries/apps'
import { useProtectedEnvironment } from '../../queries/environments'
import {
  useRefreshRollbackData,
  useRollbackData,
  type RollbackDatabase,
  type RollbackReason,
  type RollbackVerdict,
} from '../../queries/rollbackData'

// Lazy: the data dialog renders the impact panel, which renders this section.
const RollbackWithDataDialog = lazy(() =>
  import('../RollbackWithDataDialog').then((m) => ({
    default: m.RollbackWithDataDialog,
  })),
)

const OBJECTS = ['table', 'column', 'view', 'index', 'constraint'] as const
const CHANGES = [
  'removed',
  'type_changed',
  'changed',
  'now_required',
  'added_required',
  'constraint_added',
] as const
const WHY = [
  'no_history',
  'external',
  'gone',
  'unsupported',
  'stopped',
  'busy',
  'read_failed',
  'never_checked',
  'stale',
  'too_old',
  'unlinked',
  'no_access',
] as const
// Reading the schema again cannot help with these.
const NO_CHECK = ['external', 'gone', 'unsupported', 'unlinked']

const VERDICT_ICON = {
  breaking: TriangleAlertGlassIcon,
  additive: CheckGlassIcon,
  none: CheckGlassIcon,
  unknown: InfoGlassIcon,
} as const

// Anything the server says that we do not know reads as unknown, never as safe.
function known(verdict: string): RollbackVerdict {
  return Object.hasOwn(VERDICT_ICON, verdict)
    ? (verdict as RollbackVerdict)
    : 'unknown'
}

function Reason({ reason }: Readonly<{ reason: RollbackReason }>) {
  const { t } = useTranslation('deployDetail')
  const object = OBJECTS.find((o) => o === reason.object)
  const change = CHANGES.find((c) => c === reason.change)
  return (
    <li className="wrap-anywhere">
      {t('rollbackData.reason', {
        object: object ? t(`rollbackData.object.${object}`) : reason.object,
        path: [reason.table, reason.name].filter(Boolean).join('.'),
        change: change ? t(`rollbackData.change.${change}`) : reason.change,
      })}{' '}
      {reason.at ? <RelativeTime at={reason.at} /> : null}
    </li>
  )
}

function DataRollback({
  appName,
  deployId,
  onClose,
}: Readonly<{ appName: string; deployId: string; onClose: () => void }>) {
  const app = useQuery(appDetailQueryOptions(appName))
  const protectedEnv = useProtectedEnvironment(app.data ?? {})
  return (
    <Suspense fallback={null}>
      <RollbackWithDataDialog
        appName={appName}
        deployId={deployId}
        protectedEnv={protectedEnv?.protected === true}
        open
        onOpenChange={(open) => {
          if (!open) onClose()
        }}
      />
    </Suspense>
  )
}

function NextStep({
  appName,
  database,
  offerData,
}: Readonly<{
  appName: string
  database: RollbackDatabase
  offerData: boolean
}>) {
  const { t } = useTranslation('deployDetail')
  const [open, setOpen] = useState(false)
  const snapshot = database.recovery?.snapshot
  const at = database.recovery?.point_in_time?.suggested_at
  if (snapshot) {
    // Already inside the data dialog, the snapshot is the thing on offer.
    if (!offerData) return null
    return (
      <>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => {
            setOpen(true)
          }}
        >
          {t('rollbackData.withData')}
        </Button>
        {open ? (
          <DataRollback
            appName={appName}
            deployId={snapshot.deploy_id}
            onClose={() => {
              setOpen(false)
            }}
          />
        ) : null}
      </>
    )
  }
  if (at)
    return (
      <Link
        to="/databases/$name/overview"
        params={{ name: database.name }}
        search={{ restore_at: at }}
        hash="point-in-time"
        className="block underline underline-offset-4"
      >
        {t('rollbackData.pointInTime', { name: database.name })}
      </Link>
    )
  return <p>{t('rollbackData.backupFirst', { name: database.name })}</p>
}

function DatabaseLine({
  appName,
  database,
  offerData,
}: Readonly<{
  appName: string
  database: RollbackDatabase
  offerData: boolean
}>) {
  const { t } = useTranslation('deployDetail')
  const verdict = known(database.verdict)
  const Icon = VERDICT_ICON[verdict]
  const reasons = database.reasons ?? []
  const why = WHY.find((w) => w === database.why)
  const envKeys = database.env_keys ?? []
  return (
    <li className="space-y-1">
      <p className="flex items-start gap-1.5">
        <Icon
          aria-hidden="true"
          size="1.3em"
          className={
            verdict === 'breaking'
              ? 'shrink-0 text-tone-warning'
              : 'shrink-0 text-muted-foreground'
          }
        />
        <span
          className={
            verdict === 'breaking'
              ? 'font-medium wrap-anywhere'
              : 'wrap-anywhere'
          }
        >
          {t(`rollbackData.verdict.${verdict}`, {
            name: database.name || t('rollbackData.title'),
          })}
        </span>
      </p>
      {verdict === 'unknown' && database.why ? (
        <p className="pl-7 text-xs wrap-anywhere">
          {why ? t(`rollbackData.why.${why}`) : database.why}
          {envKeys.length > 0 ? ` (${envKeys.join(', ')})` : null}
        </p>
      ) : null}
      {reasons.length > 0 ? (
        <ul className="list-disc pl-7 text-xs">
          {reasons.map((r) => (
            <Reason
              key={`${r.object}/${r.table ?? ''}/${r.name}/${r.change}/${r.at ?? ''}`}
              reason={r}
            />
          ))}
        </ul>
      ) : null}
      <p className="pl-7 text-xs text-muted-foreground">
        {database.details_hidden ? (
          t('rollbackData.hidden')
        ) : database.checked_at ? (
          <>
            {t('rollbackData.checked')}{' '}
            <RelativeTime at={database.checked_at} />
          </>
        ) : (
          t('rollbackData.neverChecked')
        )}
      </p>
      {verdict === 'breaking' ? (
        <div className="pl-7">
          <NextStep
            appName={appName}
            database={database}
            offerData={offerData}
          />
        </div>
      ) : null}
    </li>
  )
}

/** RollbackDataSection says whether the older release can still read each linked database. */
export function RollbackDataSection({
  appName,
  deployId,
  enabled,
  offerData = true,
  onBlockedChange,
}: Readonly<{
  appName: string
  deployId: string | undefined
  enabled: boolean
  offerData?: boolean
  /** Set by a rollback dialog: true while confirm must wait for the check or the accept tick. */
  onBlockedChange?: (blocked: boolean) => void
}>) {
  const { t } = useTranslation('deployDetail')
  const query = useRollbackData(appName, deployId, enabled)
  const refresh = useRefreshRollbackData(appName, deployId ?? '')
  const [acceptedFor, setAcceptedFor] = useState<string | null>(null)
  const data = query.data
  const active = !!onBlockedChange && enabled && !!deployId
  // A check that failed or could not judge is as risky as a breaking one.
  const risky =
    active &&
    !query.isPending &&
    (!data || ['breaking', 'unknown'].includes(known(data.verdict)))
  const accepted = acceptedFor === deployId
  const blocked = active && (query.isPending || (risky && !accepted))
  useEffect(() => {
    onBlockedChange?.(blocked)
    return () => {
      onBlockedChange?.(false)
    }
  }, [blocked, onBlockedChange])
  if (!enabled || !deployId) return null
  // No linked database and nothing left unknown: nothing to say.
  if (data?.databases.length === 0 && known(data.verdict) === 'none' && !risky)
    return null
  const canCheck =
    !data ||
    data.databases.length === 0 ||
    data.databases.some(
      (d) => !d.details_hidden && !NO_CHECK.includes(d.why ?? ''),
    )
  return (
    <section
      aria-label={t('rollbackData.title')}
      className="space-y-1.5 rounded-md border border-border p-3 text-sm"
    >
      <h3 className="text-xs font-semibold text-muted-foreground uppercase">
        {t('rollbackData.title')}
      </h3>
      {query.isPending ? (
        <p className="text-muted-foreground">{t('rollbackData.checking')}</p>
      ) : !data || data.databases.length === 0 ? (
        <p className="flex items-start gap-1.5">
          <InfoGlassIcon aria-hidden="true" size="1.3em" className="shrink-0" />
          {t('rollbackData.unreadable')}
        </p>
      ) : (
        <ul className="space-y-2">
          {data.databases.map((d, i) => (
            <DatabaseLine
              key={d.name || `${d.why ?? ''}-${String(i)}`}
              appName={appName}
              database={d}
              offerData={offerData}
            />
          ))}
        </ul>
      )}
      {refresh.isError ? (
        <p className="wrap-anywhere text-destructive">
          {t('rollbackData.checkFailed', { message: refresh.error.message })}
        </p>
      ) : null}
      {canCheck && !query.isPending ? (
        <Button
          type="button"
          size="xs"
          variant="ghost"
          disabled={refresh.isPending}
          onClick={() => {
            refresh.mutate()
          }}
        >
          {refresh.isPending
            ? t('rollbackData.checking')
            : t('rollbackData.checkNow')}
        </Button>
      ) : null}
      {risky ? (
        <label className="flex items-start gap-2 font-medium">
          <Checkbox
            checked={accepted}
            onCheckedChange={(checked) => {
              setAcceptedFor(checked === true ? deployId : null)
            }}
          />
          {t('rollbackData.accept')}
        </label>
      ) : null}
    </section>
  )
}

/** SchemaChangedMark flags a release after which a linked schema changed. */
export function SchemaChangedMark({
  appName,
  deployId,
  status,
}: Readonly<{ appName: string; deployId: string; status?: string }>) {
  const { t } = useTranslation('deployDetail')
  const query = useRollbackData(appName, deployId, status === 'succeeded')
  const data = query.data
  if (query.isError && !data) {
    return (
      <LoadError error={query.error} onRetry={() => void query.refetch()} />
    )
  }
  const changed = (data?.databases ?? []).filter(
    (d) => d.verdict === 'breaking' || d.verdict === 'additive',
  )
  if (changed.length === 0) return null
  const breaking = changed.some((d) => d.verdict === 'breaking')
  const Icon = breaking ? TriangleAlertGlassIcon : InfoGlassIcon
  return (
    <p className="flex items-start gap-1.5 text-sm">
      <Icon
        aria-hidden="true"
        size="1.3em"
        className={breaking ? 'shrink-0 text-tone-warning' : 'shrink-0'}
      />
      {t(breaking ? 'rollbackData.markBreaking' : 'rollbackData.markChanged')}
    </p>
  )
}

// ref: 5e0687034f7f
