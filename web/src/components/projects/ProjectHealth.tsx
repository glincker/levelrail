import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TONE } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import type { StatusBucket } from '../../lib/appsListView'
import { useProjectHealth } from '../../queries/projects'
import { FailureReason } from '../apps/AppFailure'
import { AppLogo } from '../apps/AppMetaChips'

const TONE_FOR: Record<StatusBucket, { dot: string; text: string }> = {
  failing: { dot: TONE.danger.solid, text: TONE.danger.text },
  deploying: { dot: TONE.warning.solid, text: TONE.warning.text },
  stopped: { dot: TONE.neutral.solid, text: 'text-muted-foreground' },
  asleep: { dot: TONE.info.solid, text: TONE.info.text },
  running: { dot: TONE.success.solid, text: TONE.success.text },
}

/** Worst app state in a project, with the failing app and its fix link. */
export function ProjectHealthLine({
  projectId,
}: Readonly<{ projectId: string }>) {
  const { t } = useTranslation('projectHealth')
  const { data: health } = useProjectHealth(projectId)
  // Undefined while loading or on error: say nothing rather than guess.
  if (health === undefined) return null
  if (health === null) return <span className="w-full">{t('empty')}</span>
  const { worst, affected, total, app } = health
  const tone = TONE_FOR[worst]
  return (
    <span className="mt-1 flex w-full min-w-0 flex-col gap-1">
      <span className={cn('flex items-center gap-1.5 font-medium', tone.text)}>
        <span
          aria-hidden="true"
          className={cn('size-2 shrink-0 rounded-full', tone.dot)}
        />
        {t(worst, { affected, total })}
      </span>
      {worst === 'failing' ? (
        <span className="flex min-w-0 items-center gap-2">
          <AppLogo image={app.image} />
          <Link
            to="/apps/$name"
            params={{ name: app.name }}
            className="relative z-10 max-w-[40%] shrink-0 truncate text-foreground hover:underline focus-visible:rounded-sm focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
          >
            {app.name}
          </Link>
          <FailureReason status={app.status} name={app.name} />
        </span>
      ) : null}
    </span>
  )
}

// ref: c96324b55be3
