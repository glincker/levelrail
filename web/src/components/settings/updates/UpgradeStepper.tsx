import '../../../styles/upgradeMotion.css'
import { useTranslation } from 'react-i18next'
import {
  ArchiveRestoreGlassIcon,
  DownloadGlassIcon,
  CheckGlassIcon,
  HealthCheckGlassIcon,
  PowerGlassIcon,
} from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import {
  stageStatuses,
  type StageStatus,
  type UpgradeStage,
} from './updateState'

const ICON: Record<UpgradeStage, typeof PowerGlassIcon> = {
  download: DownloadGlassIcon,
  backup: ArchiveRestoreGlassIcon,
  restart: PowerGlassIcon,
  verify: HealthCheckGlassIcon,
}

const NODE: Record<StageStatus, string> = {
  done: 'border-success/40 bg-success/10 text-success',
  current: 'border-primary bg-primary/10 text-primary',
  upcoming: 'border-border bg-muted/40 text-muted-foreground',
}

export function UpgradeStepper({ stage }: { stage: UpgradeStage }) {
  const { t } = useTranslation('updates')
  return (
    <ol aria-label={t('stepper.label')} className="grid grid-cols-4">
      {stageStatuses(stage).map((s, i) => {
        const Icon = s.status === 'done' ? CheckGlassIcon : ICON[s.id]
        return (
          <li
            key={s.id}
            aria-current={s.status === 'current' ? 'step' : undefined}
            className="relative flex min-w-0 flex-col items-center gap-1.5 text-center"
          >
            {i > 0 ? (
              <span
                aria-hidden
                className={cn(
                  'absolute top-4 right-1/2 left-[-50%] mx-6 h-0.5 rounded-full transition-colors duration-500 motion-reduce:transition-none',
                  s.status === 'upcoming' ? 'bg-border' : 'bg-success/50',
                )}
              />
            ) : null}
            <span
              className={cn(
                'relative grid size-9 place-items-center rounded-full border transition-colors duration-500 motion-reduce:transition-none',
                NODE[s.status],
              )}
            >
              {s.status === 'current' ? (
                <span
                  aria-hidden
                  className="upg-ring absolute inset-0 rounded-full border border-primary"
                />
              ) : null}
              <Icon size="1.4em" aria-hidden="true" />
            </span>
            <span
              className={cn(
                'max-w-full px-1 text-xs break-words',
                s.status === 'current'
                  ? 'font-medium text-foreground'
                  : 'text-muted-foreground',
              )}
            >
              {t(`stepper.step.${s.id}`)}
            </span>
            <span className="sr-only">{t(`stepper.status.${s.status}`)}</span>
          </li>
        )
      })}
    </ol>
  )
}
