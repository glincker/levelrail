import { useEffect, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CronPreview } from '../CronPreview'
import { scheduleToCron } from '../../lib/scheduleWords'
import { Button } from '@/components/ui/button'

// A half typed phrase is not yet a mistake, so "cannot read" waits this long.
const PAUSE_MS = Number(import.meta.env.VITE_CRON_WORDS_PAUSE_MS) || 1000

// CronWordsOffer turns a typed phrase into a cron the reader accepts or ignores.
export function CronWordsOffer({
  text,
  timezone,
  onUse,
  blurred = false,
}: Readonly<{
  text: string
  /** Only when the form knows its zone, so the previewed runs are not guessed. */
  timezone?: string
  onUse: (cron: string) => void
  blurred?: boolean
}>) {
  const { t } = useTranslation('backups', { useSuspense: false })
  const [settled, setSettled] = useState('')
  useEffect(() => {
    const id = setTimeout(() => {
      setSettled(text)
    }, PAUSE_MS)
    return () => {
      clearTimeout(id)
    }
  }, [text])
  const result = scheduleToCron(text)
  if (result.type === 'passthrough') return null
  if (result.type === 'unreadable' && !blurred && settled !== text) return null
  if (result.type !== 'cron') {
    return (
      <p role="status" className="text-xs text-warning">
        {t(`scheduleWords.${result.type}`, {
          choices:
            result.type === 'interval' ? result.nearest.join(', ') : undefined,
        })}
      </p>
    )
  }
  return (
    <div role="status" className="space-y-1">
      <Button
        type="button"
        variant="outline"
        size="xs"
        onClick={() => {
          onUse(result.cron)
        }}
      >
        {t('scheduleWords.use', { cron: result.cron })}
      </Button>
      {timezone === undefined ? null : (
        <CronPreview cron={result.cron} timezone={timezone} />
      )}
    </div>
  )
}

// ref: 1bd00677ead0
