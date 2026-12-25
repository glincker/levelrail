import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  CircleMinusGlassIcon,
  CircleXGlassIcon,
  PencilGlassIcon,
  PlayGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import type { Tone } from '@/components/kit/tone'
import { Button } from '@/components/ui/button'
import { CardSkeleton } from '@/components/ui/card-skeleton'
import { RoleGate } from '@/components/ui/RoleGate'
import { StatusBadge } from '@/components/ui/status-badge'
import { RelativeTime } from '../kit'
import {
  useDeploySmoke,
  useRunSmokeChecks,
  useSmokeChecks,
} from '../../queries/deploySmoke'
import type {
  SmokeOutcome,
  SmokeRun,
  SmokeState,
} from '../../types/deploySmoke'
import { SmokeChecksDialog } from './SmokeChecksDialog'

const STATE_TONE: Record<SmokeState, Tone> = {
  passed: 'success',
  failed: 'danger',
  skipped: 'warning',
  pending: 'info',
  off: 'neutral',
  none: 'neutral',
}

const OUTCOME_ICON: Record<SmokeOutcome, UiIcon> = {
  passed: CircleCheckGlassIcon,
  failed: CircleXGlassIcon,
  skipped: CircleMinusGlassIcon,
}

const OUTCOME_CLASS: Record<SmokeOutcome, string> = {
  passed: 'text-tone-success',
  failed: 'text-tone-danger',
  skipped: 'text-muted-foreground',
}

function RunResults({ run }: { run: SmokeRun }) {
  const { t } = useTranslation('deploySafety')
  return (
    <div className="space-y-1.5">
      <p className="text-xs text-muted-foreground">
        {t(`smoke.trigger.${run.trigger}`)}{' '}
        <RelativeTime at={run.finished_at} />
      </p>
      {run.results.length === 0 ? (
        <p className="text-sm break-words text-muted-foreground">
          {run.message}
        </p>
      ) : (
        <ul className="divide-y divide-border/60">
          {run.results.map((r) => {
            const Icon = OUTCOME_ICON[r.outcome]
            return (
              <li key={r.path} className="flex items-start gap-2 py-1.5">
                <Icon
                  className={`mt-0.5 size-4 shrink-0 ${OUTCOME_CLASS[r.outcome]}`}
                  aria-hidden="true"
                />
                <div className="min-w-0 flex-1 text-sm">
                  <span className="font-mono break-all text-foreground">
                    {r.path}
                  </span>
                  <span className="sr-only">
                    {t(`smoke.state.${r.outcome}`)}
                  </span>
                  {r.error ? (
                    <p className="text-xs break-words text-muted-foreground">
                      {r.error}
                    </p>
                  ) : null}
                </div>
                <span className="shrink-0 text-xs text-muted-foreground tabular-nums">
                  {r.code
                    ? t('smoke.answered', { code: r.code, ms: r.latency_ms })
                    : null}
                </span>
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}

/** SmokeChecksCard shows what this deploy's smoke checks found and lets an operator edit or run them. */
export function SmokeChecksCard({
  appName,
  deployId,
}: {
  appName: string
  deployId: string
}) {
  const { t } = useTranslation('deploySafety')
  const [editing, setEditing] = useState(false)
  const checks = useSmokeChecks(appName)
  const result = useDeploySmoke(appName, deployId)
  const run = useRunSmokeChecks(appName)

  if (checks.isPending || result.isPending) {
    return <CardSkeleton titleWidth="w-32" rows={1} />
  }
  if (!checks.data || !result.data) {
    return (
      <section className="flex flex-wrap items-center gap-2 rounded-lg border border-border px-3 py-2 text-sm text-muted-foreground">
        {t('smoke.unavailable')}
        <Button
          variant="outline"
          size="sm"
          onClick={() => {
            void checks.refetch()
            void result.refetch()
          }}
        >
          {t('smoke.retry')}
        </Button>
      </section>
    )
  }

  const { state, runs } = result.data
  const hasPaths = checks.data.checks.length > 0
  // A manual run asks the live release, which may not be the deploy on screen.
  const elsewhere =
    run.data && run.data.deploy_id !== deployId ? run.data.run : null

  return (
    <section
      aria-label={t('smoke.title')}
      className="space-y-2 rounded-lg border border-border px-3 py-2"
    >
      <div className="flex flex-wrap items-center gap-2">
        <h3 className="text-sm font-semibold text-foreground">
          {t('smoke.title')}
        </h3>
        <StatusBadge
          tone={STATE_TONE[state]}
          label={t(`smoke.state.${state}`)}
        />
        <div className="ml-auto flex flex-wrap gap-2">
          {hasPaths ? (
            <RoleGate ability="deploy">
              <Button
                variant="outline"
                size="sm"
                disabled={run.isPending}
                onClick={() => {
                  run.mutate()
                }}
              >
                <PlayGlassIcon className="size-4" aria-hidden="true" />
                {run.isPending ? t('smoke.running') : t('smoke.run')}
              </Button>
            </RoleGate>
          ) : null}
          <RoleGate ability="deploy">
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                setEditing(true)
              }}
            >
              <PencilGlassIcon className="size-4" aria-hidden="true" />
              {hasPaths ? t('smoke.edit') : t('smoke.setUp')}
            </Button>
          </RoleGate>
        </div>
      </div>
      {runs.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t(`smoke.hint.${hasPaths && state !== 'off' ? 'waiting' : 'off'}`)}
        </p>
      ) : null}
      {runs.map((r) => (
        <RunResults key={r.trigger} run={r} />
      ))}
      <div aria-live="polite">
        {elsewhere ? (
          <>
            <p className="text-sm text-muted-foreground">
              {t('smoke.otherRelease')}
            </p>
            <RunResults run={elsewhere} />
          </>
        ) : null}
        {run.isError ? (
          <p className="text-sm text-tone-danger">{run.error.message}</p>
        ) : null}
      </div>
      {editing ? (
        <SmokeChecksDialog
          appName={appName}
          saved={checks.data}
          onClose={() => {
            setEditing(false)
          }}
        />
      ) : null}
    </section>
  )
}
