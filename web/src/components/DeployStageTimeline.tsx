import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleGlassIcon,
  CircleMinusGlassIcon,
  CircleQuestionMarkGlassIcon,
  LoaderCircleGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { TONE } from '@/components/kit/tone'
import type { DeployStage, DeployStageStatus } from '../lib/deployStages'
import { formatDurationMs } from '../lib/deployDuration'
import { useNowTick } from '../hooks/useNowTick'
import { BuildStagesPanel } from './buildStages/BuildStagesPanel'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { SpinIcon } from '@/components/ui/levelrail-loader'

// The at-a-glance primary element for the live deploy view (Build, then
// Roll out), the Jenkins/GitHub-Actions-style stage list the app
// overview's "Deploy in progress" banner links into. See
// lib/deployStages.ts for how each stage's status is derived; this
// component only renders it.
export function DeployStageTimeline({
  stages,
  appName,
  deployId,
}: {
  stages: DeployStage[]
  /** With a deploy id, the recorded build stage graph shows under the list. */
  appName?: string
  deployId?: string
}) {
  const { t } = useTranslation('deploys')
  return (
    <Card>
      <CardHeader>
        <CardTitle className="text-sm font-semibold text-foreground">
          {t('stages.title')}
        </CardTitle>
      </CardHeader>
      <CardContent>
        <ol className="space-y-4">
          {stages.map((stage) => (
            <DeployStageRow key={stage.key} stage={stage} />
          ))}
        </ol>
        {appName && deployId ? (
          <div className="mt-4">
            <BuildStagesPanel appName={appName} deployId={deployId} />
          </div>
        ) : null}
      </CardContent>
    </Card>
  )
}

const STATUS_ICON: Record<DeployStageStatus, UiIcon> = {
  pending: CircleGlassIcon,
  running: LoaderCircleGlassIcon,
  done: CircleCheckGlassIcon,
  failed: CircleAlertGlassIcon,
  skipped: CircleMinusGlassIcon,
  unknown: CircleQuestionMarkGlassIcon,
}

const STATUS_ICON_CLASS: Record<DeployStageStatus, string> = {
  pending: 'text-muted-foreground',
  running: 'text-primary lr-spin',
  done: TONE.success.text,
  failed: 'text-destructive',
  skipped: 'text-muted-foreground/60',
  unknown: 'text-muted-foreground/60',
}

function statusLabelKey(status: DeployStageStatus) {
  switch (status) {
    case 'pending':
      return 'stages.status.pending' as const
    case 'running':
      return 'stages.status.running' as const
    case 'done':
      return 'stages.status.done' as const
    case 'failed':
      return 'stages.status.failed' as const
    case 'skipped':
      return 'stages.status.skipped' as const
    case 'unknown':
      return 'stages.status.unknown' as const
  }
}

function DeployStageRow({ stage }: { stage: DeployStage }) {
  useTranslation('buildAdvice', { useSuspense: false })
  const { t } = useTranslation('deploys')
  const StatusIcon = STATUS_ICON[stage.status]
  const elapsed = useStageElapsed(stage)

  return (
    <li className="flex items-start gap-3">
      <SpinIcon
        icon={StatusIcon}
        className={`mt-0.5 size-5 shrink-0 ${STATUS_ICON_CLASS[stage.status]}`}
        aria-hidden="true"
      />
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
          <span className="text-sm font-medium text-foreground">
            {stage.label}
          </span>
          <span className="text-xs text-muted-foreground">
            {t(statusLabelKey(stage.status))}
          </span>
          {elapsed ? (
            <span className="text-xs text-muted-foreground/70">{elapsed}</span>
          ) : null}
        </div>
        {stage.detail ? (
          <p
            className={`mt-0.5 text-xs ${
              stage.status === 'failed'
                ? 'text-destructive'
                : 'text-muted-foreground'
            }`}
          >
            {stage.detail}
          </p>
        ) : null}
      </div>
    </li>
  )
}

// useStageElapsed live-ticks a running stage's elapsed time once a second,
// or formats a finished stage's fixed duration once. Pending, skipped,
// and unknown stages have no meaningful duration to show.
function useStageElapsed(stage: DeployStage): string | null {
  const now = useNowTick(stage.status === 'running' && !!stage.startedAt)

  if (stage.status === 'running' && stage.startedAt) {
    return formatDurationMs(now - new Date(stage.startedAt).getTime())
  }
  if (
    (stage.status === 'done' || stage.status === 'failed') &&
    stage.startedAt &&
    stage.finishedAt
  ) {
    return formatDurationMs(
      new Date(stage.finishedAt).getTime() -
        new Date(stage.startedAt).getTime(),
    )
  }
  return null
}
