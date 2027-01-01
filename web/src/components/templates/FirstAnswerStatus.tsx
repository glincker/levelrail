import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CircleCheckGlassIcon,
  LoaderCircleGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { GlassTile } from '@/components/ui/glass-tile'
import { useFirstAnswer } from '../../queries/firstAnswer'

const GIVE_UP_MS = 5 * 60_000

/** Polls a new install until its login page answers, then says where and how fast. */
export function FirstAnswerStatus({
  name,
  since,
  onOpen,
}: Readonly<{ name: string; since: string; onOpen?: () => void }>) {
  const { t } = useTranslation('templates')
  const [expired, setExpired] = useState(false)
  useEffect(() => {
    const timer = setTimeout(() => {
      setExpired(true)
    }, GIVE_UP_MS)
    return () => {
      clearTimeout(timer)
    }
  }, [])
  const { data, error } = useFirstAnswer(name, since, expired)
  const answered = data?.status === 'answered'
  const gaveUp = expired && !answered
  const reason = data?.detail || error?.message

  return (
    <div className="flex flex-wrap items-center gap-3 rounded-xl border border-border p-3">
      <GlassTile
        size="sm"
        tone={answered ? 'success' : gaveUp ? 'warning' : 'muted'}
      >
        {answered ? (
          <CircleCheckGlassIcon />
        ) : gaveUp ? (
          <TriangleAlertGlassIcon />
        ) : (
          <LoaderCircleGlassIcon className="animate-pulse motion-reduce:animate-none" />
        )}
      </GlassTile>
      <p
        role="status"
        className="min-w-0 flex-1 basis-56 text-sm break-words text-foreground"
      >
        {answered
          ? t('firstAnswer.answered', {
              path: data.path,
              seconds: Math.round((data.took_ms ?? 0) / 1000),
            })
          : gaveUp
            ? t('firstAnswer.gaveUp', {
                reason: reason ?? t('firstAnswer.noReason'),
              })
            : t('firstAnswer.waiting')}
      </p>
      {onOpen ? (
        <Button type="button" size="sm" onClick={onOpen}>
          {t('hostWarnings.continue')}
        </Button>
      ) : null}
    </div>
  )
}

// ref: f11fc39d4d41
