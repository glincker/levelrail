import { useRef } from 'react'
import { useVirtualizer } from '@tanstack/react-virtual'
import { AppRow } from '@/components/AppRow'
import { ListFilterInput } from '@/components/ListFilterInput'
import { useListFilter } from '@/components/useListFilter'
import { Card } from '@/components/ui/card'
import type { AppListEntry } from '@/types/appDetail'

export const SEARCH_AFTER = 8

export function EnvironmentAppList({ apps }: { apps: AppListEntry[] }) {
  const { query, setQuery, shown } = useListFilter(apps, (a) => a.name)
  const parentRef = useRef<HTMLDivElement>(null)
  const virtualizer = useVirtualizer({
    count: shown.length,
    getScrollElement: () => parentRef.current,
    getItemKey: (index) => shown[index]?.name ?? index,
    estimateSize: () => 64,
    overscan: 8,
  })
  return (
    <div className="space-y-2">
      {apps.length > SEARCH_AFTER || query ? (
        <ListFilterInput
          value={query}
          onChange={setQuery}
          matched={shown.length}
        />
      ) : null}
      <Card
        ref={parentRef}
        hidden={shown.length === 0}
        className="h-[70vh] gap-0 overflow-auto py-0"
      >
        <div
          style={{ height: virtualizer.getTotalSize(), position: 'relative' }}
        >
          {virtualizer.getVirtualItems().map((virtualRow) => {
            const app = shown[virtualRow.index]
            if (!app) return null
            return (
              <div
                key={virtualRow.key}
                data-index={virtualRow.index}
                ref={virtualizer.measureElement}
                className="absolute top-0 left-0 w-full"
                style={{
                  transform: `translateY(${String(virtualRow.start)}px)`,
                }}
              >
                <AppRow app={app} />
              </div>
            )
          })}
        </div>
      </Card>
    </div>
  )
}

// ref: 62995997d687
