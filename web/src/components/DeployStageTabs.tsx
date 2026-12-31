import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleDashedGlassIcon,
  LoaderCircleGlassIcon,
} from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import type { DeployStage } from '../lib/deployStages'
import { formatDeployDuration } from '../lib/deployDuration'
import { cn } from '@/lib/utils'
import { SpinIcon } from '@/components/ui/levelrail-loader'

export interface StageTab {
  id: string
  label: string
  stage?: DeployStage
  hint?: string
}

function StageIcon({ stage }: { stage?: DeployStage }) {
  const cls = 'size-4 shrink-0'
  switch (stage?.status) {
    case 'done':
      return (
        <CircleCheckGlassIcon
          size="1.4em"
          className={cn(cls, 'text-success')}
        />
      )
    case 'failed':
      return (
        <CircleAlertGlassIcon
          size="1.4em"
          className={cn(cls, 'text-tone-danger')}
        />
      )
    case 'running':
      return (
        <SpinIcon
          icon={LoaderCircleGlassIcon}
          size="1.4em"
          className={cn(cls, 'lr-spin text-info motion-reduce:animate-none')}
        />
      )
    default:
      return (
        <CircleDashedGlassIcon
          size="1.4em"
          className={cn(cls, 'text-muted-foreground')}
        />
      )
  }
}

export function DeployStageTabs({
  tabs,
  value,
  onChange,
}: {
  tabs: StageTab[]
  value: string
  onChange: (id: string) => void
}) {
  const { t } = useTranslation('deploys')
  return (
    <div
      role="tablist"
      aria-label={t('stageTabs.ariaLabel')}
      className="flex gap-1 overflow-x-auto border-b border-border"
    >
      {tabs.map((tab) => {
        const active = tab.id === value
        const duration =
          tab.stage?.startedAt && tab.stage.status !== 'pending'
            ? formatDeployDuration(tab.stage.startedAt, tab.stage.finishedAt)
            : ''
        return (
          <button
            key={tab.id}
            type="button"
            role="tab"
            aria-selected={active}
            onClick={() => {
              onChange(tab.id)
            }}
            className={cn(
              '-mb-px flex shrink-0 items-center gap-2 border-b-2 px-3 py-2 text-sm font-medium outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring/60',
              active
                ? 'border-state-selected-border text-foreground'
                : 'border-transparent text-muted-foreground hover:text-foreground',
            )}
          >
            {tab.stage ? <StageIcon stage={tab.stage} /> : null}
            {tab.label}
            {duration ? (
              <span className="font-mono text-xs font-normal text-muted-foreground">
                {duration}
              </span>
            ) : null}
            {tab.hint ? (
              <span className="rounded-full bg-muted px-1.5 text-xs font-normal text-muted-foreground">
                {tab.hint}
              </span>
            ) : null}
          </button>
        )
      })}
    </div>
  )
}
