import * as React from 'react'
import { useVirtualizer } from '@tanstack/react-virtual'
import { shortcutLabel } from '@/lib/platform'
import type { PaletteItem } from './commandPaletteData'
import type { RowDragProps } from '../hooks/usePinDrop'
import { ResultRow } from './commandPaletteEntries'

export type PaletteEntry =
  | { type: 'header'; key: string; label: string }
  | { type: 'item'; key: string; item: PaletteItem; index: number }

export const VIRTUALIZE_ABOVE = 50
const ROW_HEIGHT = 32
const LIST_HEIGHT = 320

const GROUP_SHORTCUTS = 4

function Header({ label, shortcut }: { label: string; shortcut?: number }) {
  return (
    <p
      aria-hidden="true"
      className="flex items-center justify-between px-3 pt-2 pb-1 text-xs font-medium tracking-wide text-muted-foreground"
    >
      {label}
      {shortcut && shortcut <= GROUP_SHORTCUTS ? (
        <span className="font-mono text-xs opacity-70">
          {shortcutLabel('alt', String(shortcut))}
        </span>
      ) : null}
    </p>
  )
}

function headerOrdinal(entries: readonly PaletteEntry[], at: number): number {
  return entries.slice(0, at + 1).filter((e) => e.type === 'header').length
}

function VirtualEntries({
  entries,
  activeIndex,
  query,
  optionId,
  onSelect,
  rowDrag,
  scrollRef,
}: ListProps & { scrollRef: React.RefObject<HTMLDivElement | null> }) {
  const virtualizer = useVirtualizer({
    count: entries.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => ROW_HEIGHT,
    // Rows with a description are taller than headers, so each one is measured.
    measureElement: (el) => (el as HTMLElement).offsetHeight || ROW_HEIGHT,
    overscan: 8,
    initialRect: { width: 480, height: LIST_HEIGHT },
  })
  const activeEntry = entries.findIndex(
    (e) => e.type === 'item' && e.index === activeIndex,
  )
  React.useEffect(() => {
    if (activeEntry >= 0) virtualizer.scrollToIndex(activeEntry)
  }, [activeEntry, virtualizer])

  return (
    <div className="relative" style={{ height: virtualizer.getTotalSize() }}>
      {virtualizer.getVirtualItems().map((row) => {
        const entry = entries[row.index]
        if (!entry) return null
        return (
          <div
            key={entry.key}
            ref={virtualizer.measureElement}
            data-index={row.index}
            className="absolute top-0 start-0 w-full"
            style={{ transform: `translateY(${row.start}px)` }}
          >
            {entry.type === 'header' ? (
              <Header
                label={entry.label}
                shortcut={headerOrdinal(entries, row.index)}
              />
            ) : (
              <ResultRow
                item={entry.item}
                optionId={optionId(entry.item)}
                active={entry.index === activeIndex}
                query={query}
                onSelect={() => onSelect(entry.item)}
                drag={rowDrag?.(entry.item)}
              />
            )}
          </div>
        )
      })}
    </div>
  )
}

interface ListProps {
  entries: readonly PaletteEntry[]
  activeIndex: number
  query: string
  optionId: (item: PaletteItem) => string
  onSelect: (item: PaletteItem) => void
  /** Drag handlers for rows that can be pinned. */
  rowDrag?: (item: PaletteItem) => RowDragProps | undefined
}

export function PaletteList({
  entries,
  label,
  ...props
}: ListProps & { label: string }) {
  const scrollRef = React.useRef<HTMLDivElement>(null)
  const itemCount = entries.filter((e) => e.type === 'item').length
  return (
    <div
      id="command-palette-listbox"
      ref={scrollRef}
      role="listbox"
      aria-label={label}
      className="max-h-[28rem] min-h-0 flex-1 overflow-y-auto overscroll-contain p-2.5"
    >
      {itemCount > VIRTUALIZE_ABOVE ? (
        <VirtualEntries entries={entries} scrollRef={scrollRef} {...props} />
      ) : (
        entries.map((entry) =>
          entry.type === 'header' ? (
            <Header
              key={entry.key}
              label={entry.label}
              shortcut={headerOrdinal(entries, entries.indexOf(entry))}
            />
          ) : (
            <ResultRow
              key={entry.key}
              item={entry.item}
              optionId={props.optionId(entry.item)}
              active={entry.index === props.activeIndex}
              query={props.query}
              onSelect={() => props.onSelect(entry.item)}
              drag={props.rowDrag?.(entry.item)}
            />
          ),
        )
      )}
    </div>
  )
}
