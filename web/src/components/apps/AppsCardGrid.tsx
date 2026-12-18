import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CARD_BATCH } from '@/lib/appsCardBatch'
import { Button } from '@/components/ui/button'
import type { AppListEntry } from '../../types/appDetail'
import { CARD_GRID_CLASS } from './AppCardSkeleton'
import { AppPreviewCard } from './AppPreviewCard'

export default function AppsCardGrid({
  apps,
  staticNames,
  selected,
  onSelect,
}: Readonly<{
  apps: readonly AppListEntry[]
  staticNames: ReadonlySet<string>
  selected: readonly string[]
  onSelect: (name: string, checked: boolean) => void
}>) {
  const { t } = useTranslation('appRows')
  const [limit, setLimit] = useState(CARD_BATCH)
  const listRef = useRef<HTMLUListElement>(null)
  const focusFrom = useRef<number | null>(null)
  // A new filter or search result starts again from the first batch.
  const signature = `${apps.length}:${apps[0]?.name ?? ''}`
  const [seen, setSeen] = useState(signature)
  if (seen !== signature) {
    setSeen(signature)
    setLimit(CARD_BATCH)
  }
  useEffect(() => {
    const from = focusFrom.current
    if (from === null) return
    focusFrom.current = null
    const target = listRef.current?.children[from]
    const focusable = target?.querySelector<HTMLElement>('a[href], button')
    focusable?.focus()
  }, [limit])
  if (apps.length === 0) {
    return (
      <p className="rounded-lg border border-dashed border-border p-6 text-center text-sm text-muted-foreground">
        {t('card.empty')}
      </p>
    )
  }
  const shown = apps.slice(0, limit)
  const remaining = apps.length - shown.length
  return (
    <>
      <ul
        ref={listRef}
        aria-label={t('card.listLabel')}
        className={CARD_GRID_CLASS}
      >
        {shown.map((app) => (
          <AppPreviewCard
            key={app.name}
            app={app}
            isStatic={staticNames.has(app.name)}
            selected={selected.includes(app.name)}
            onSelect={onSelect}
          />
        ))}
      </ul>
      {remaining > 0 ? (
        <div className="mt-3 flex justify-center">
          <Button
            variant="outline"
            size="sm"
            onClick={() => {
              focusFrom.current = shown.length
              setLimit((n) => n + CARD_BATCH)
            }}
          >
            {t('card.showMore', { count: remaining })}
          </Button>
        </div>
      ) : null}
    </>
  )
}
