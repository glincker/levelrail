import { useTranslation } from 'react-i18next'
import { PinGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import { formatDate, formatTime } from '../../lib/formatDate'
import type { Snapshot } from '../../types/timeMachine'
import { groupByDay } from './sentence'
import { useSentenceText } from './useSentenceText'

export function SnapshotTimeline({
  snapshots,
  selectedId,
  onSelect,
  onPin,
  pinBusy,
}: Readonly<{
  snapshots: Snapshot[]
  selectedId?: number
  onSelect: (id: number) => void
  onPin: (snapshot: Snapshot) => void
  pinBusy: boolean
}>) {
  const { t } = useTranslation('timeMachine')
  const sentence = useSentenceText()
  return (
    <div className="space-y-4">
      {groupByDay(snapshots).map((group) => (
        <section key={group.day} className="space-y-1.5">
          <h2 className="text-xs font-medium text-muted-foreground">
            {formatDate(new Date(group.day))}
          </h2>
          <ul className="space-y-1.5">
            {group.items.map((s) => {
              const { who, what } = sentence(s)
              const time = formatTime(new Date(s.at))
              return (
                <li
                  key={s.id}
                  className={cn(
                    'flex items-start gap-1 rounded-lg border border-border p-1',
                    s.id === selectedId && 'border-primary bg-muted',
                  )}
                >
                  <button
                    type="button"
                    aria-current={s.id === selectedId ? 'true' : undefined}
                    className="min-w-0 flex-1 rounded-md px-2 py-1 text-left text-sm hover:bg-muted/60 focus-visible:outline-2 focus-visible:outline-ring"
                    onClick={() => {
                      onSelect(s.id)
                    }}
                  >
                    <span className="block wrap-anywhere">
                      <span className="font-medium">{who}</span>
                      {': '}
                      {what}
                    </span>
                    <span className="mt-0.5 flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
                      <time dateTime={s.at}>{time}</time>
                      {s.label ? (
                        <Badge variant="muted">{s.label}</Badge>
                      ) : null}
                      {s.pinned ? <span>{t('row.pinned')}</span> : null}
                    </span>
                  </button>
                  <Button
                    type="button"
                    size="icon-xs"
                    variant={s.pinned ? 'secondary' : 'ghost'}
                    aria-pressed={s.pinned}
                    aria-label={t('row.pin', { time })}
                    disabled={pinBusy}
                    onClick={() => {
                      onPin(s)
                    }}
                  >
                    <PinGlassIcon size="1.2em" aria-hidden="true" />
                  </Button>
                </li>
              )
            })}
          </ul>
        </section>
      ))}
    </div>
  )
}

// ref: 19c051c09765
