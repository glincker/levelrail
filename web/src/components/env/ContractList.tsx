import { useRef, type ReactNode } from 'react'
import { useVirtualizer } from '@tanstack/react-virtual'

const VIRTUALIZE_AFTER = 50
const ESTIMATED_ROW_PX = 44

interface ContractListProps<T> {
  items: T[]
  label: string
  itemKey: (item: T, index: number) => string
  renderItem: (item: T, index: number) => ReactNode
}

function VirtualItems<T>({
  items,
  label,
  itemKey,
  renderItem,
}: ContractListProps<T>) {
  const scrollRef = useRef<HTMLDivElement>(null)
  const virtualizer = useVirtualizer({
    count: items.length,
    getScrollElement: () => scrollRef.current,
    estimateSize: () => ESTIMATED_ROW_PX,
    overscan: 8,
  })
  return (
    <div ref={scrollRef} className="max-h-80 overflow-auto">
      <ul
        aria-label={label}
        className="relative"
        style={{ height: virtualizer.getTotalSize() }}
      >
        {virtualizer.getVirtualItems().map((v) => {
          const item = items[v.index]
          if (item === undefined) return null
          return (
            <li
              key={itemKey(item, v.index)}
              data-index={v.index}
              ref={virtualizer.measureElement}
              className="absolute inset-x-0 border-b border-border"
              style={{ transform: `translateY(${String(v.start)}px)` }}
            >
              {renderItem(item, v.index)}
            </li>
          )
        })}
      </ul>
    </div>
  )
}

// Past 50 rows the list is virtualized; shorter ones render plainly for screen readers.
export function ContractList<T>(props: ContractListProps<T>) {
  if (props.items.length > VIRTUALIZE_AFTER) return <VirtualItems {...props} />
  return (
    <ul aria-label={props.label} className="divide-y divide-border">
      {props.items.map((item, i) => (
        <li key={props.itemKey(item, i)}>{props.renderItem(item, i)}</li>
      ))}
    </ul>
  )
}
