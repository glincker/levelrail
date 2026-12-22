import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { formatTime } from '@/lib/formatDate'
import type { JudgedRelease, ReleaseVerdict } from '../../types/badRelease'
import { releaseLabel } from '../../lib/releaseLabel'
import { ClipReveal } from '@/components/ui/ClipReveal'

const TONE: Record<ReleaseVerdict, string> = {
  good: 'border-tone-success-border bg-tone-success-soft text-tone-success',
  worse: 'border-tone-danger bg-tone-danger/15 text-tone-danger',
  not_enough_data: 'border-dashed border-border text-muted-foreground',
}

/** Releases oldest to newest, coloured by verdict, with the first bad one marked. */
export function ReleaseStrip({
  releases,
  firstBadId,
  selectedId,
  onSelect,
}: {
  releases: JudgedRelease[]
  firstBadId?: string
  selectedId?: string
  onSelect: (id: string) => void
}) {
  const { t } = useTranslation('badRelease')
  return (
    <ol
      aria-label={t('strip')}
      className="flex items-stretch gap-1 overflow-x-auto p-0.5"
    >
      {releases.map((r) => (
        <li key={r.deploy_id} className="min-w-24 flex-1">
          <button
            type="button"
            aria-pressed={r.deploy_id === selectedId}
            onClick={() => {
              onSelect(r.deploy_id)
            }}
            className={cn(
              'flex h-full w-full flex-col items-center gap-0.5 rounded-md border px-2 py-1.5 text-xs outline-none focus-visible:ring-2 focus-visible:ring-ring aria-pressed:border-state-accent aria-pressed:bg-state-selected',
              TONE[r.verdict],
            )}
          >
            <span className="max-w-full truncate font-mono font-medium text-foreground">
              <ClipReveal text={releaseLabel(r)} />
              {releaseLabel(r)}
            </span>
            <span>{t(`verdict.${r.verdict}`)}</span>
            <span className="text-muted-foreground">
              {formatTime(r.from, { month: 'short', day: 'numeric' })}
            </span>
            {r.deploy_id === firstBadId ? (
              <span className="rounded bg-tone-danger px-1 font-semibold text-background">
                {t('firstBad')}
              </span>
            ) : null}
            {r.live ? (
              <span className="text-muted-foreground">{t('live')}</span>
            ) : null}
          </button>
        </li>
      ))}
    </ol>
  )
}

// ref: 26a611cff48a
