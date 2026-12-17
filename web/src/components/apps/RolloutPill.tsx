import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import { TONE } from '@/components/kit/tone'

/** Marks an app whose new release is starting while the previous one still serves. */
export function RolloutPill({
  rollout,
  className,
}: Readonly<{ rollout?: string; className?: string }>) {
  const { t } = useTranslation('appRows')
  if (rollout !== 'updating') return null
  return (
    <span
      className={cn(
        'inline-flex shrink-0 items-center gap-1 text-xs font-medium whitespace-nowrap',
        TONE.info.text,
        className,
      )}
    >
      <span
        aria-hidden="true"
        className={cn(
          'size-1.5 animate-pulse rounded-full motion-reduce:animate-none',
          TONE.info.solid,
        )}
      />
      {t('status.updating')}
    </span>
  )
}

// ref: 24b887154d54
