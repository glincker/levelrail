import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ChevronDownGlassIcon, ChevronRightGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { ContainerOutput } from './databases/ContainerOutput'
import { fetchApp } from '../queries/apps'
import { useDatabaseProvision } from '../queries/databaseProvision'
import { triggerDeploy } from '../queries/deploys'
import { DATA_DELETING_FIX_IDS, useApplyFix } from '../queries/fixit'
import {
  stuckKeys,
  useStuck,
  type StuckAction,
  type StuckCause,
  type StuckKind,
} from '../queries/stuck'
import { formatDateTime } from '@/lib/formatDate'
import { ClipReveal } from '@/components/ui/ClipReveal'

function formatDuration(seconds: number): string {
  if (seconds < 90) return `${Math.max(seconds, 0)}s`
  const minutes = Math.round(seconds / 60)
  if (minutes < 120) return `${minutes}m`
  return `${Math.round(minutes / 60)}h`
}

// Server labels with a translation; others (crash fixes) show as sent.
const ACTION_KEYS: Record<string, string> = {
  'Free space': 'freeSpace',
  'Open logs': 'openLogs',
  'Open node': 'openNode',
  'Open nodes': 'openNodes',
  'Check registry credentials': 'checkRegistry',
  'Open build settings': 'openBuildSettings',
  'Edit environment': 'editEnvironment',
}

// Deterministic "why is this not running" panel. Collapsed while the
// resource is healthy or recently non-ready, expanded once it has been
// non-ready longer than the server's APP_STUCK_THRESHOLD.
export function StuckPanel({
  kind,
  name,
  appName,
  defaultOpen = true,
}: {
  kind: StuckKind
  name: string
  appName?: string
  // False on sub pages so the page content stays in view.
  defaultOpen?: boolean
}) {
  const { t } = useTranslation('fixit')
  const { data, refetch, isFetching } = useStuck(kind, name)
  const [override, setOverride] = useState<boolean | null>(null)
  if (!data || data.ready) {
    return null
  }
  const classified = data.causes.some((c) => c.cause_kind)
  const failing = classified || data.causes.some((c) => c.code === 'CRASHLOOP')
  const open = override ?? (defaultOpen && (data.stuck || failing))
  return (
    <section
      className="rounded-lg border border-border p-3 text-sm"
      data-testid="stuck-panel"
      aria-label={t('stuck.title')}
    >
      <Button
        type="button"
        variant="ghost"
        size="sm"
        aria-expanded={open}
        onClick={() => {
          setOverride(!open)
        }}
      >
        {open ? (
          <ChevronDownGlassIcon size="1.4em" />
        ) : (
          <ChevronRightGlassIcon size="1.4em" />
        )}
        <span className="font-medium">{t('stuck.title')}</span>
        <Badge variant={data.stuck ? 'destructive' : 'warning'}>
          {t('stuck.notReadyFor', {
            duration: formatDuration(data.not_ready_seconds),
          })}
        </Badge>
      </Button>
      {open ? (
        <div className="mt-3 space-y-3">
          {data.causes.length === 0 ? (
            <p className="text-muted-foreground">{t('stuck.noCauses')}</p>
          ) : (
            data.causes.map((cause) => (
              <CauseCard
                key={cause.code}
                cause={cause}
                appName={appName ?? (kind === 'app' ? name : undefined)}
                onRecheck={() => void refetch()}
                rechecking={isFetching}
                invalidateKey={stuckKeys.detail(kind, name)}
              />
            ))
          )}
          {kind === 'database' ? (
            <DatabaseCrashOutput name={name} classified={classified} />
          ) : null}
          {data.timeline.length > 0 ? (
            <div>
              <p className="text-xs font-medium text-muted-foreground">
                {t('stuck.timeline')}
              </p>
              <ul className="mt-1 space-y-1">
                {data.timeline.map((c) => (
                  <li
                    key={`${c.type}-${c.since}`}
                    className="font-mono text-xs text-muted-foreground"
                  >
                    {formatDateTime(new Date(c.since))} {c.type}={c.status} (
                    {c.reason})
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
        </div>
      ) : null}
    </section>
  )
}

function DatabaseCrashOutput({
  name,
  classified,
}: {
  name: string
  classified: boolean
}) {
  const { data } = useDatabaseProvision(name)
  if (!data?.failure) return null
  // The cause card above already states the classified reason.
  const failure = classified
    ? { ...data.failure, cause: undefined }
    : data.failure
  return <ContainerOutput failure={failure} />
}

export function CauseCard({
  cause,
  appName,
  onRecheck,
  rechecking,
  invalidateKey,
}: {
  cause: StuckCause
  appName?: string
  onRecheck: () => void
  rechecking: boolean
  invalidateKey: readonly string[]
}) {
  const { t } = useTranslation('fixit')
  const { t: tdb } = useTranslation('databases')
  const kind = cause.cause_kind
  const title = kind
    ? tdb(`provision.cause.${kind}.title` as 'provision.title', {
        defaultValue: cause.title,
      })
    : t(`stuck.cause.${cause.code}.title` as 'stuck.title', {
        defaultValue: cause.title,
      })
  const explanation = kind
    ? tdb(`provision.cause.${kind}.hint` as 'provision.title', {
        defaultValue: cause.explanation,
      })
    : t(`stuck.cause.${cause.code}.hint` as 'stuck.title', {
        defaultValue: cause.explanation,
      })
  return (
    <div className="rounded-lg border border-border p-3">
      <div className="flex flex-wrap items-center gap-2">
        <p className="font-medium text-foreground">{title}</p>
        <Badge
          variant={cause.confidence === 'high' ? 'destructive' : 'warning'}
        >
          {cause.confidence === 'high'
            ? t('stuck.confidenceHigh')
            : t('stuck.confidenceMedium')}
        </Badge>
      </div>
      <p className="mt-1 text-muted-foreground">{explanation}</p>
      {cause.evidence.length > 0 ? (
        <ul className="mt-2 space-y-1" aria-label={t('stuck.evidence')}>
          {cause.evidence.map((e) => (
            <li
              key={e}
              className="truncate font-mono text-xs text-muted-foreground"
            >
              <ClipReveal text={e} />
              {e}
            </li>
          ))}
        </ul>
      ) : null}
      <div className="mt-3 flex flex-wrap gap-2">
        {cause.actions.map((a, i) => (
          <ActionButton
            primary={i === 0}
            key={`${a.type}-${a.fix_id ?? a.href ?? ''}`}
            action={a}
            appName={appName}
            onRecheck={onRecheck}
            rechecking={rechecking}
            invalidateKey={invalidateKey}
          />
        ))}
      </div>
    </div>
  )
}

export function ActionButton({
  action,
  appName,
  onRecheck,
  rechecking,
  invalidateKey,
  primary,
}: {
  action: StuckAction
  appName?: string
  onRecheck: () => void
  rechecking: boolean
  invalidateKey: readonly string[]
  // The first link of a cause is its fix, so it stands out.
  primary?: boolean
}) {
  const { t } = useTranslation('fixit')
  const actionKey = ACTION_KEYS[action.label]
  const label = actionKey
    ? t(`stuck.action.${actionKey}` as 'stuck.title', {
        defaultValue: action.label,
      })
    : action.label
  const qc = useQueryClient()
  const applyFix = useApplyFix()
  const [confirmFix, setConfirmFix] = useState(false)
  function runFix(confirm?: boolean) {
    if (!action.fix_id) return
    applyFix.mutate(
      confirm ? { id: action.fix_id, confirm } : { id: action.fix_id },
      {
        onSuccess: () => {
          toast.add({ title: t('stuck.fixApplied'), type: 'success' })
          void qc.invalidateQueries({ queryKey: invalidateKey })
        },
        onError: (err) => {
          toast.add({
            title: t('stuck.fixFailed', { message: err.message }),
            type: 'error',
          })
        },
      },
    )
  }
  const retry = useMutation({
    mutationFn: async () => {
      if (!appName) return
      const app = await fetchApp(appName)
      await triggerDeploy(appName, { image: app.image })
    },
    onSuccess: () => {
      toast.add({ title: t('stuck.retryStarted'), type: 'success' })
      void qc.invalidateQueries({ queryKey: invalidateKey })
    },
    onError: (err: Error) => {
      toast.add({
        title: t('stuck.retryFailed', { message: err.message }),
        type: 'error',
      })
    },
  })

  switch (action.type) {
    case 'fix':
      return (
        <>
          <Button
            type="button"
            size="sm"
            disabled={applyFix.isPending || !action.fix_id}
            onClick={() => {
              if (DATA_DELETING_FIX_IDS.has(action.fix_id ?? ''))
                setConfirmFix(true)
              else runFix()
            }}
          >
            {applyFix.isPending ? t('applying') : label}
          </Button>
          <ConfirmDialog
            open={confirmFix}
            onOpenChange={setConfirmFix}
            tone="destructive"
            title={t('confirmDelete.title')}
            description={t('confirmDelete.body')}
            confirmLabel={t('apply')}
            onConfirm={() => {
              setConfirmFix(false)
              runFix(true)
            }}
          />
        </>
      )
    case 'recheck':
      return (
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={rechecking}
          onClick={onRecheck}
        >
          {t('stuck.recheck')}
        </Button>
      )
    case 'retry_deploy':
      return (
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={retry.isPending || !appName}
          onClick={() => {
            retry.mutate()
          }}
        >
          {retry.isPending ? t('stuck.retrying') : t('stuck.retryDeploy')}
        </Button>
      )
    default:
      return action.href ? (
        <a
          href={action.href}
          className={cn(
            buttonVariants({
              variant: primary ? 'default' : 'outline',
              size: 'sm',
            }),
          )}
        >
          {label}
        </a>
      ) : null
  }
}
