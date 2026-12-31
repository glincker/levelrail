import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  InfoGlassIcon,
  LoaderCircleGlassIcon,
  TriangleAlertGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { TONE, type Tone } from '../kit/tone'
import { cn } from '@/lib/utils'
import type { DeployAction, DeployState } from '../../lib/deployState'
import { useDeployDetailT } from './useDeployDetailT'
import { FieldLabel } from '@/components/ui/typography'
import { SpinIcon } from '@/components/ui/levelrail-loader'
import { StatusBadge } from '@/components/ui/status-badge'
import { useAbilities } from '@/hooks/useAbilities'
import { useDeploySmoke, useSmokeChecks } from '../../queries/deploySmoke'
import type { SmokeState } from '../../types/deploySmoke'
import { SmokeChecksDialog } from '../deploySmoke/SmokeChecksDialog'

const TONE_ICON: Record<Tone, UiIcon> = {
  neutral: InfoGlassIcon,
  info: LoaderCircleGlassIcon,
  success: CircleCheckGlassIcon,
  warning: TriangleAlertGlassIcon,
  danger: CircleAlertGlassIcon,
  accent: InfoGlassIcon,
}

const SMOKE_TONE: Record<SmokeState, Tone> = {
  passed: 'success',
  failed: 'danger',
  skipped: 'warning',
  pending: 'info',
  off: 'neutral',
  none: 'neutral',
}

// What the smoke checks found, or an offer to add one when none is set.
function SmokeSummary({
  appName,
  deployId,
}: {
  appName: string
  deployId: string
}) {
  const { t } = useTranslation('deploySafety')
  const { can } = useAbilities()
  const [editing, setEditing] = useState(false)
  const checks = useSmokeChecks(appName)
  const result = useDeploySmoke(appName, deployId)
  if (!checks.data || !result.data) return null

  const { state, runs } = result.data
  const unset = checks.data.checks.length === 0
  const failures = runs
    .flatMap((r) => r.results)
    .filter((r) => r.outcome === 'failed')

  return (
    <div className="space-y-1">
      <div className="flex flex-wrap items-center gap-2 text-sm">
        <span className="font-medium text-foreground">{t('smoke.title')}</span>
        <StatusBadge
          tone={SMOKE_TONE[state]}
          label={t(`smoke.state.${state}`)}
        />
        {unset && can('deploy') ? (
          <Button
            variant="link"
            size="sm"
            onClick={() => {
              setEditing(true)
            }}
          >
            {t('smoke.offer')}
          </Button>
        ) : null}
      </div>
      {state === 'failed'
        ? failures.map((r, i) => (
            <p
              key={`${r.path}-${String(i)}`}
              className="text-sm break-all text-muted-foreground"
            >
              <span className="font-mono text-foreground">{r.path}</span>{' '}
              {r.error}
            </p>
          ))
        : null}
      {editing ? (
        <SmokeChecksDialog
          appName={appName}
          saved={checks.data}
          onClose={() => {
            setEditing(false)
          }}
        />
      ) : null}
    </div>
  )
}

/** DeployStatusCard is the single authoritative statement of where a deploy is. */
export function DeployStatusCard({
  appName,
  deployId,
  state,
  onOpenBuild,
}: {
  appName: string
  deployId: string
  state: DeployState
  onOpenBuild: () => void
}) {
  const { t: dt, msg } = useDeployDetailT()
  const StateIcon = TONE_ICON[state.tone]
  const spinning = state.phase === 'building' || state.phase === 'rolling_out'

  return (
    <section
      aria-label={dt('state.title')}
      aria-live="polite"
      className={cn(
        'space-y-3 rounded-lg border p-4',
        TONE[state.tone].border,
        TONE[state.tone].soft,
      )}
    >
      <div className="flex items-start gap-3">
        <SpinIcon
          icon={StateIcon}
          className={cn(
            'mt-0.5 size-6 shrink-0',
            TONE[state.tone].text,
            spinning && !state.stuck && 'lr-spin',
          )}
          aria-hidden="true"
        />
        <div className="min-w-0 space-y-1">
          <FieldLabel>{msg(state.label)}</FieldLabel>
          <p className="text-sm text-foreground">{msg(state.headline)}</p>
          {state.next ? (
            <p className="text-sm text-muted-foreground">{msg(state.next)}</p>
          ) : null}
        </div>
      </div>

      {state.disagreement ? (
        <p className="flex items-start gap-2 rounded-md bg-background/60 px-3 py-2 text-sm text-muted-foreground">
          <InfoGlassIcon
            className="mt-0.5 size-5 shrink-0 text-tone-info"
            aria-hidden="true"
          />
          {msg(state.disagreement)}
        </p>
      ) : null}

      {state.stuck && state.stuckCause ? (
        <div className="space-y-2 rounded-md border border-tone-warning-border bg-background/60 px-3 py-2">
          <p className="text-sm font-medium text-foreground">
            {dt('state.stuck.title')}
          </p>
          <p className="text-sm text-muted-foreground">
            {msg(state.stuckCause)}
          </p>
        </div>
      ) : null}

      {state.phase === 'live' && !state.isStatic ? (
        <SmokeSummary appName={appName} deployId={deployId} />
      ) : null}

      {state.actions.length > 0 ? (
        <div className="flex flex-wrap gap-2">
          {state.actions.map((action) => (
            <ActionButton
              key={action}
              action={action}
              appName={appName}
              label={dt(`state.action.${action}`)}
              onOpenBuild={onOpenBuild}
            />
          ))}
        </div>
      ) : null}
    </section>
  )
}

function ActionButton({
  action,
  appName,
  label,
  onOpenBuild,
}: {
  action: DeployAction
  appName: string
  label: string
  onOpenBuild: () => void
}) {
  if (action === 'buildTab') {
    return (
      <Button variant="outline" size="sm" onClick={onOpenBuild}>
        {label}
      </Button>
    )
  }
  const link = (() => {
    switch (action) {
      case 'containerLogs':
        return <Link to="/apps/$name/logs" params={{ name: appName }} />
      case 'healthPath':
        return <Link to="/apps/$name/health" params={{ name: appName }} />
      case 'network':
        return <Link to="/apps/$name/network" params={{ name: appName }} />
      case 'redeploy':
        return <Link to="/apps/$name/source" params={{ name: appName }} />
      default:
        return <Link to="/apps/$name/deploys" params={{ name: appName }} />
    }
  })()
  return (
    <Button variant="outline" size="sm" nativeButton={false} render={link}>
      {label}
    </Button>
  )
}
