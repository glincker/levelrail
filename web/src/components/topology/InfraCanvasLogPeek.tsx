import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Popover as PopoverPrimitive } from '@base-ui/react/popover'
import { XGlassIcon } from '@thesvg/ui-react'
import { stripAnsiCodes } from '../../lib/ansi'
import { buildLiveLogStreamUrl } from '../../queries/liveLogs'

// Peek shows a glance, not history: the full tail lives on the logs tab.
const LOG_PEEK_LINES = 20
// Distance from the bottom that still counts as "following".
const FOLLOW_SLACK_PX = 8

interface PeekLine {
  id: number
  text: string
}

function lineText(raw: string): string {
  let text = raw
  try {
    const parsed: unknown = JSON.parse(raw)
    if (
      typeof parsed === 'object' &&
      parsed !== null &&
      'line' in parsed &&
      typeof parsed.line === 'string'
    ) {
      text = parsed.line
    }
  } catch {
    // A bare payload is the line itself.
  }
  return stripAnsiCodes(text)
}

// One EventSource per mounted peek, closed on unmount.
function useLogPeekLines(app: string): {
  lines: PeekLine[]
  failed: boolean
} {
  const [lines, setLines] = useState<PeekLine[]>([])
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    let id = 0
    const es = new EventSource(buildLiveLogStreamUrl(app))
    es.onmessage = (event: MessageEvent<string>) => {
      const next = { id: id++, text: lineText(event.data) }
      setLines((prev) => [...prev, next].slice(-LOG_PEEK_LINES))
    }
    // CLOSED means the server refused (401/403/404); transient drops reconnect.
    es.onerror = () => {
      if (es.readyState === EventSource.CLOSED) setFailed(true)
    }
    return () => es.close()
  }, [app])
  return { lines, failed }
}

export function InfraCanvasLogPeek({
  app,
  anchor,
  onClose,
}: {
  app: string
  anchor: Element | null
  onClose: () => void
}) {
  const { t } = useTranslation('infraCanvas')
  const { lines, failed } = useLogPeekLines(app)
  const [follow, setFollow] = useState(true)
  const listRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const el = listRef.current
    if (follow && el) el.scrollTop = el.scrollHeight
  }, [lines, follow])

  const onScroll = useCallback(() => {
    const el = listRef.current
    if (!el) return
    const atBottom =
      el.scrollHeight - el.scrollTop - el.clientHeight <= FOLLOW_SLACK_PX
    setFollow(atBottom)
  }, [])

  return (
    <PopoverPrimitive.Root
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <PopoverPrimitive.Portal>
        <PopoverPrimitive.Positioner
          anchor={anchor}
          side="bottom"
          align="start"
          sideOffset={6}
          className="isolate z-50"
        >
          <PopoverPrimitive.Popup
            aria-label={t('peek.label', { name: app })}
            className="z-50 flex w-96 max-w-[90vw] flex-col gap-2 menu-surface motion-overlay rounded-container p-2.5 text-sm text-popover-foreground outline-hidden"
          >
            <div className="flex items-center gap-2">
              <PopoverPrimitive.Title className="min-w-0 flex-1 truncate font-medium">
                {t('peek.title', { name: app })}
              </PopoverPrimitive.Title>
              <label className="flex items-center gap-1.5 text-xs text-muted-foreground">
                <input
                  type="checkbox"
                  checked={follow}
                  onChange={(e) => setFollow(e.target.checked)}
                />
                {t('peek.follow')}
              </label>
              <button
                type="button"
                aria-label={t('peek.close')}
                onClick={onClose}
                className="inline-flex size-6 items-center justify-center rounded-md text-muted-foreground hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
              >
                <XGlassIcon className="size-4" aria-hidden="true" />
              </button>
            </div>
            <div
              ref={listRef}
              role="log"
              aria-label={t('peek.lines')}
              tabIndex={0}
              onScroll={onScroll}
              className="h-48 overflow-y-auto rounded-md bg-background/60 p-2 font-mono text-xs/5 wrap-anywhere whitespace-pre-wrap motion-reduce:scroll-auto"
            >
              {failed ? (
                <p role="alert" className="text-destructive">
                  {t('peek.failed')}
                </p>
              ) : lines.length === 0 ? (
                <p className="text-muted-foreground">{t('peek.waiting')}</p>
              ) : (
                lines.map((l) => <div key={l.id}>{l.text}</div>)
              )}
            </div>
            <Link
              to="/apps/$name/logs"
              params={{ name: app }}
              onClick={onClose}
              className="self-start text-xs text-primary hover:underline focus-visible:ring-2 focus-visible:ring-ring"
            >
              {t('peek.openFull')}
            </Link>
          </PopoverPrimitive.Popup>
        </PopoverPrimitive.Positioner>
      </PopoverPrimitive.Portal>
    </PopoverPrimitive.Root>
  )
}

// ref: 2c87c1d05e8f
