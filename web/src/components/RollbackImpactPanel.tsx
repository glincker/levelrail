import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowRightGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { formatBytes, formatNanoCpus } from '../lib/format'
import { rollbackImpact } from '../lib/rollbackImpact'
import { useDeployCompareQuery } from '../queries/deployCompare'
import { gitSourceQueryOptions } from '../queries/gitSources'
import type { DeployCompare } from '../types/deployCompare'
import { DeployRefLine } from './deploy/DeployRefLine'
import { RollbackDataSection } from './deploy/RollbackDataSection'

const MAX_KEYS = 6

function value(field: string, v: string, none: string): string {
  if (!v) return none
  if (
    field === 'resources.memory_bytes' ||
    field === 'resources.swap_memory_bytes'
  )
    return formatBytes(Number(v))
  if (field === 'resources.nano_cpus') return formatNanoCpus(Number(v))
  return v
}

function Keys({ label, keys }: { label: string; keys: string[] }) {
  const { t } = useTranslation('deploys')
  if (keys.length === 0) return null
  const shown = keys.slice(0, MAX_KEYS)
  const more = keys.length - shown.length
  return (
    <li className="flex flex-wrap items-baseline gap-x-2">
      <span className="text-muted-foreground">{label}</span>
      <span className="font-mono text-xs break-all">
        {shown.join(', ')}
        {more > 0
          ? ` ${t('rollbackWithData.impact.more', { count: more })}`
          : ''}
      </span>
    </li>
  )
}

export function RollbackImpactView({ compare }: { compare: DeployCompare }) {
  const { t } = useTranslation('deploys')
  const none = t('rollbackWithData.impact.none')
  const r = rollbackImpact(compare)
  const hasEnv =
    r.envDropped.length + r.envRestored.length + r.envReverted.length > 0
  return (
    <section
      aria-label={t('rollbackWithData.impact.title')}
      className="space-y-1.5 rounded-md border border-border bg-muted/40 p-3 text-sm"
    >
      <h3 className="text-xs font-semibold text-muted-foreground uppercase">
        {t('rollbackWithData.impact.title')}
      </h3>
      <ul className="space-y-1">
        {r.image ? (
          <li className="flex flex-wrap items-center gap-x-2">
            <span className="text-muted-foreground">
              {t('rollbackWithData.impact.image')}
            </span>
            <span className="min-w-0 font-mono text-xs break-all">
              {r.image.now}
            </span>
            <ArrowRightGlassIcon aria-hidden className="size-4 shrink-0" />
            <span className="min-w-0 font-mono text-xs break-all">
              {r.image.after}
            </span>
          </li>
        ) : (
          <li className="text-muted-foreground">
            {t('rollbackWithData.impact.sameImage')}
          </li>
        )}
        {r.restored.map((c) => (
          <li key={c.field} className="flex flex-wrap items-center gap-x-2">
            <span className="text-muted-foreground">
              {t(
                `rollbackWithData.impact.fields.${c.field.split('.')[0] ?? c.field}`,
                {
                  defaultValue: c.field,
                },
              )}
            </span>
            <span className="font-mono text-xs">
              {value(c.field, c.now, none)}
            </span>
            <ArrowRightGlassIcon aria-hidden className="size-4 shrink-0" />
            <span className="font-mono text-xs">
              {value(c.field, c.after, none)}
            </span>
          </li>
        ))}
        <Keys
          label={t('rollbackWithData.impact.envRestored')}
          keys={r.envRestored}
        />
        <Keys
          label={t('rollbackWithData.impact.envReverted')}
          keys={r.envReverted}
        />
        <Keys
          label={t('rollbackWithData.impact.envDropped')}
          keys={r.envDropped}
        />
        {r.configRestored && r.restored.length === 0 && !hasEnv ? (
          <li className="text-muted-foreground">
            {t('rollbackWithData.impact.sameConfig')}
          </li>
        ) : null}
        {!r.configRestored ? (
          <li className="text-muted-foreground">
            {t('rollbackWithData.impact.noSnapshot')}
          </li>
        ) : null}
      </ul>
      <p className="text-xs text-muted-foreground">
        {t('rollbackWithData.impact.kept')}
      </p>
    </section>
  )
}

// A rollback does not turn auto deploy off, so the next push or release undoes it.
function AutoDeployWarning({
  appName,
  enabled,
}: {
  appName: string
  enabled: boolean
}) {
  const { t } = useTranslation('deploys')
  const { data } = useQuery({ ...gitSourceQueryOptions(appName), enabled })
  const mode = data?.trigger_mode
  if (mode !== 'push' && mode !== 'release') return null
  return (
    <p role="alert" className="text-sm text-warning">
      {t(`rollbackWithData.impact.autoDeploy.${mode}`)}{' '}
      <Link
        to="/apps/$name/source"
        params={{ name: appName }}
        className="font-medium underline underline-offset-2"
      >
        {t('rollbackWithData.impact.autoDeploy.turnOff')}
      </Link>
    </p>
  )
}

/** RollbackImpactPanel shows what rolling back to a release would change; a failed comparison says so and rollback stays allowed. */
export function RollbackImpactPanel({
  appName,
  targetDeployId,
  enabled,
  offerData = true,
  onBlockedChange,
}: {
  appName: string
  targetDeployId: string | undefined
  enabled: boolean
  /** False inside the roll back with data dialog, which already offers it. */
  offerData?: boolean
  onBlockedChange?: (blocked: boolean) => void
}) {
  const { t } = useTranslation('deployDetail')
  const { data, isPending, isError, refetch } = useDeployCompareQuery(
    appName,
    targetDeployId,
    enabled,
  )
  // Reserve the panel's height so the dialog does not jump when the comparison lands.
  let impact = null
  if (enabled && targetDeployId && isPending)
    impact = <Skeleton aria-hidden className="h-24 w-full" />
  else if (data?.from) impact = <RollbackImpactView compare={data} />
  // Without this an unreadable comparison looks like a rollback that changes nothing.
  else if (enabled && isError)
    impact = (
      <div className="flex flex-wrap items-center gap-2 text-sm">
        <p role="status" className="text-muted-foreground">
          {t('rollbackCompare.failed')}
        </p>
        <Button
          type="button"
          size="sm"
          variant="outline"
          onClick={() => void refetch()}
        >
          {t('rollbackCompare.retry')}
        </Button>
      </div>
    )
  return (
    <>
      <AutoDeployWarning appName={appName} enabled={enabled} />
      <DeployRefLine
        appName={appName}
        deployId={targetDeployId}
        label={t('stepNav.target')}
        enabled={enabled}
      />
      {impact}
      <RollbackDataSection
        appName={appName}
        deployId={targetDeployId}
        enabled={enabled}
        offerData={offerData}
        onBlockedChange={onBlockedChange}
      />
    </>
  )
}
