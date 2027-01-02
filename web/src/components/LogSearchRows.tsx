import { useEffect, useState } from 'react'
import { useVirtualizer } from '@tanstack/react-virtual'
import { LogLevelGutter } from './LogLevelChips'
import { bucketOf } from '../lib/logLevels'
import type { LogEntry } from '../types/logs'
import { logTone, type LogTone } from '../lib/logTone'
import { formatTime } from '@/lib/formatDate'
import { stripAnsi } from '@/lib/stripAnsi'

const ROW_HEIGHT_PX = 22
const TONE_CLASS: Record<LogTone, string> = {
  error: 'text-glinr-code-log-error',
  warning: 'text-glinr-code-log-warn',
  system: 'text-glinr-code-muted italic',
  normal: 'text-glinr-code-fg',
}

// The virtualized result list of the log search. With `wrap` rows take the
// height of their wrapped text and are measured; otherwise each is one line.
export function LogSearchRows({
  entries,
  showContainer,
  wrap,
  selected,
  onSelect,
}: {
  entries: LogEntry[]
  showContainer: boolean
  wrap: boolean
  selected: number | null
  onSelect: (index: number) => void
}) {
  // State-backed callback ref: useVirtualizer needs a re-render once the
  // scroll container mounts so getScrollElement has something to measure.
  const [scrollEl, setScrollEl] = useState<HTMLDivElement | null>(null)
  const virtualizer = useVirtualizer({
    count: entries.length,
    getScrollElement: () => scrollEl,
    estimateSize: () => ROW_HEIGHT_PX,
    overscan: 20,
  })

  useEffect(() => {
    if (scrollEl && selected !== null)
      virtualizer.scrollToIndex(selected, { align: 'auto' })
  }, [scrollEl, selected, virtualizer])

  return (
    <div
      ref={setScrollEl}
      className="h-[50vh] overflow-auto rounded-lg border border-glinr-code-border bg-glinr-code-bg font-mono text-xs leading-5 text-glinr-code-fg"
    >
      <div style={{ height: virtualizer.getTotalSize(), position: 'relative' }}>
        {virtualizer.getVirtualItems().map((virtualRow) => {
          const entry = entries[virtualRow.index]
          if (!entry) {
            return null
          }
          const isSelected = selected === virtualRow.index
          const text = entry.structured
            ? formatStructuredFields(entry.fields, entry.message)
            : entry.message
          const tone = logTone(entry.stream, text)
          return (
            <div
              key={virtualRow.key}
              data-index={virtualRow.index}
              ref={virtualizer.measureElement}
              role="button"
              tabIndex={0}
              aria-pressed={isSelected}
              onClick={() => {
                onSelect(virtualRow.index)
              }}
              onKeyDown={(e) => {
                if (e.key === 'Enter' || e.key === ' ') {
                  e.preventDefault()
                  onSelect(virtualRow.index)
                }
              }}
              style={{
                position: 'absolute',
                top: 0,
                left: 0,
                width: '100%',
                height: wrap ? undefined : ROW_HEIGHT_PX,
                transform: `translateY(${virtualRow.start}px)`,
              }}
              className={`flex cursor-pointer gap-2 pr-3 focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset hover:bg-glinr-code-line-highlight ${
                wrap ? 'items-start' : 'items-baseline truncate'
              } ${isSelected ? 'bg-glinr-code-selection' : ''}`}
            >
              <LogLevelGutter
                level={entry.level}
                bucket={bucketOf(entry.level)}
              />
              <span className="shrink-0 text-glinr-code-log-timestamp tabular-nums">
                {formatTime(new Date(entry.timestamp))}
              </span>
              <span
                className={`shrink-0 rounded px-1 text-[0.65rem] uppercase ${
                  tone === 'error'
                    ? 'bg-glinr-code-log-error-bg text-glinr-code-log-error'
                    : 'bg-glinr-code-line-highlight text-glinr-code-muted'
                }`}
              >
                {entry.stream}
              </span>
              {entry.container && showContainer ? (
                <span className="shrink-0 font-mono text-[0.65rem] text-glinr-code-log-timestamp">
                  {entry.container.slice(0, 8)}
                </span>
              ) : null}
              {entry.count && entry.count > 1 ? (
                <span
                  className="shrink-0 rounded bg-glinr-code-log-warn-bg px-1 text-[0.65rem] text-glinr-code-log-warn"
                  title={`${formatTime(new Date(entry.first ?? entry.timestamp))} - ${formatTime(new Date(entry.last ?? entry.timestamp))}`}
                >
                  {`x${String(entry.count)}`}
                </span>
              ) : null}
              {entry.structured ? (
                <span className="shrink-0 rounded bg-tone-info-soft px-1 text-[0.65rem] uppercase text-tone-info">
                  json
                </span>
              ) : null}
              <span
                className={`${
                  wrap
                    ? 'min-w-0 flex-1 wrap-anywhere whitespace-pre-wrap'
                    : 'truncate whitespace-pre'
                } ${TONE_CLASS[tone]}`}
              >
                {stripAnsi(text)}
              </span>
            </div>
          )
        })}
      </div>
    </div>
  )
}

// Structured entries render as compact `key=value` pairs, keeping the row a
// single line for the virtualizer; the detail panel shows the pretty JSON.
function formatStructuredFields(
  fields: Record<string, unknown> | undefined,
  fallbackMessage: string,
): string {
  if (!fields || Object.keys(fields).length === 0) {
    return fallbackMessage
  }
  return Object.entries(fields)
    .map(
      ([key, value]) =>
        `${key}=${typeof value === 'string' ? value : JSON.stringify(value)}`,
    )
    .join(' ')
}
