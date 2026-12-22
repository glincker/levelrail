import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Dialog as PresentPrimitive } from '@base-ui/react/dialog'
import {
  ArrowLeftGlassIcon,
  ArrowRightGlassIcon,
  Maximize2GlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { usePrefersReducedMotion } from '@/hooks/usePrefersReducedMotion'
import {
  loadPresentSettings,
  PRESENT_INTERVAL_CHOICES,
  storePresentSettings,
  type PresentSettings,
} from '@/lib/presentSettings'
import { DEFAULT_TIME_RANGE_KEY, resolveTimeRange } from '@/lib/timeRange'
import type { DashboardDoc } from '@/types/dashboards'
import { DashboardGrid } from './DashboardGrid'
import { WidgetBody } from './WidgetBody'

// A wall screen has no one pressing Refresh, so manual boards still update.
const REFRESH_SECONDS = Number(
  import.meta.env.VITE_PRESENT_REFRESH_SECONDS || 60,
)
// Root font size scales every rem, so widgets read from across a room.
const BIG_TYPE = '[font-size:125%]'

export interface PresentBoard {
  id: string
  name: string
  doc: DashboardDoc
}

const noop = () => undefined

function BoardPanel({ doc }: { doc: DashboardDoc }) {
  const { t } = useTranslation('present')
  const [now, setNow] = useState(() => new Date())
  const refresh = doc.refresh_seconds || REFRESH_SECONDS
  useEffect(() => {
    const id = window.setInterval(() => setNow(new Date()), refresh * 1000)
    return () => window.clearInterval(id)
  }, [refresh])
  const range = useMemo(
    () => resolveTimeRange(doc.time_range ?? DEFAULT_TIME_RANGE_KEY, now),
    [doc.time_range, now],
  )
  if (doc.widgets.length === 0) {
    return <p className="text-muted-foreground">{t('stage.empty')}</p>
  }
  return (
    <DashboardGrid
      widgets={doc.widgets}
      editing={false}
      onChange={noop}
      renderBody={(w) => <WidgetBody w={w} range={range} />}
    />
  )
}

/** Full screen rotation over the given boards; Escape or leaving browser full screen closes it. */
export function PresentStage({
  boards,
  seconds,
  onExit,
}: {
  boards: PresentBoard[]
  seconds: number
  onExit: () => void
}) {
  const { t } = useTranslation('present')
  const reduced = usePrefersReducedMotion()
  const [index, setIndex] = useState(0)
  const [held, setHeld] = useState(false)
  const [focused, setFocused] = useState(false)
  const popupRef = useRef<HTMLDivElement>(null)
  const count = boards.length
  const current = boards[index % count]
  const rotating = !reduced && !held && !focused && count > 1

  useEffect(() => {
    if (!rotating) return
    const id = window.setTimeout(
      () => setIndex((i) => (i + 1) % count),
      seconds * 1000,
    )
    return () => window.clearTimeout(id)
  }, [rotating, index, seconds, count])

  useEffect(() => {
    const root = document.documentElement
    root.classList.add(BIG_TYPE)
    // The browser eats Escape in full screen, so leaving it has to close us too.
    let wasFull = Boolean(document.fullscreenElement)
    const onChange = () => {
      if (document.fullscreenElement) wasFull = true
      else if (wasFull) onExit()
    }
    document.addEventListener('fullscreenchange', onChange)
    return () => {
      document.removeEventListener('fullscreenchange', onChange)
      root.classList.remove(BIG_TYPE)
    }
  }, [onExit])

  const step = (by: number) => setIndex((i) => (i + by + count) % count)
  const status = reduced
    ? t('stage.reducedMotion')
    : held || focused
      ? t('stage.paused')
      : t('stage.rotating', { seconds })

  return (
    <PresentPrimitive.Root
      open
      onOpenChange={(open) => {
        if (!open) onExit()
      }}
    >
      <PresentPrimitive.Portal>
        <PresentPrimitive.Popup
          ref={popupRef}
          initialFocus={popupRef}
          onKeyDown={(e) => {
            if (e.key === 'ArrowRight') step(1)
            else if (e.key === 'ArrowLeft') step(-1)
          }}
          className="fixed inset-0 z-50 flex flex-col gap-4 bg-background p-6 text-foreground outline-none motion-safe:animate-in motion-safe:fade-in-0"
        >
          <div className="flex flex-wrap items-center justify-between gap-3">
            <PresentPrimitive.Title className="min-w-0 truncate text-4xl font-semibold">
              {current?.name}
            </PresentPrimitive.Title>
            <div className="flex items-center gap-2">
              <p role="status" className="text-sm text-muted-foreground">
                {t('stage.position', {
                  current: (index % count) + 1,
                  total: count,
                })}
                {', '}
                {status}
              </p>
              <Button
                variant="outline"
                size="icon-sm"
                disabled={count < 2}
                aria-label={t('stage.previous')}
                onClick={() => step(-1)}
              >
                <ArrowLeftGlassIcon size="1.4em" />
              </Button>
              <Button
                variant="outline"
                size="icon-sm"
                disabled={count < 2}
                aria-label={t('stage.next')}
                onClick={() => step(1)}
              >
                <ArrowRightGlassIcon size="1.4em" />
              </Button>
              {reduced ? null : (
                <Button
                  variant="outline"
                  size="sm"
                  aria-pressed={held}
                  onClick={() => setHeld((v) => !v)}
                >
                  {t('stage.pause')}
                </Button>
              )}
              <Button variant="outline" size="sm" onClick={onExit}>
                <XGlassIcon size="1.4em" data-icon="inline-start" />
                {t('stage.exit')}
              </Button>
            </div>
          </div>
          <div
            role="region"
            aria-label={current?.name}
            tabIndex={0}
            onFocus={() => setFocused(true)}
            onBlur={(e) => {
              if (!e.currentTarget.contains(e.relatedTarget)) setFocused(false)
            }}
            className="min-h-0 flex-1 overflow-y-auto rounded-lg p-1 outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            {current ? (
              <div
                key={current.id}
                className="motion-safe:animate-in motion-safe:fade-in-0 motion-safe:duration-500"
              >
                <BoardPanel doc={current.doc} />
              </div>
            ) : null}
          </div>
        </PresentPrimitive.Popup>
      </PresentPrimitive.Portal>
    </PresentPrimitive.Root>
  )
}

/** The Present button, its prefilled setup (tabs and interval) and the running presentation. */
export function DashboardPresent({ boards }: { boards: PresentBoard[] }) {
  const { t } = useTranslation('present')
  const [open, setOpen] = useState(false)
  const [running, setRunning] = useState(false)
  const [settings, setSettings] = useState<PresentSettings>(loadPresentSettings)
  const enteredFull = useRef(false)
  const chosen = boards.filter((b) => !settings.skipped.includes(b.id))

  function save(next: PresentSettings) {
    setSettings(next)
    storePresentSettings(next)
  }

  function start() {
    if (chosen.length === 0) return
    // Needs the click gesture; without full screen the overlay still covers the page.
    const root = document.documentElement
    enteredFull.current =
      !document.fullscreenElement && 'requestFullscreen' in root
    if (enteredFull.current) {
      void root.requestFullscreen().catch(() => undefined)
    }
    setOpen(false)
    setRunning(true)
  }

  const exit = useMemo(
    () => () => {
      if (enteredFull.current && document.fullscreenElement) {
        void document.exitFullscreen().catch(() => undefined)
      }
      enteredFull.current = false
      setRunning(false)
    },
    [],
  )

  if (boards.length === 0) return null
  return (
    <>
      <Button variant="outline" size="sm" onClick={() => setOpen(true)}>
        <Maximize2GlassIcon size="1.4em" data-icon="inline-start" />
        {t('button')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="sm"
        title={t('setup.title')}
        subtitle={t('setup.description')}
      >
        <div className="space-y-4">
          <fieldset className="space-y-2">
            <legend className="mb-2 text-sm font-medium">
              {t('setup.tabs')}
            </legend>
            {boards.map((b) => (
              <Label key={b.id} className="flex items-center gap-2">
                <Checkbox
                  checked={!settings.skipped.includes(b.id)}
                  onCheckedChange={(on) =>
                    save({
                      ...settings,
                      skipped: on
                        ? settings.skipped.filter((id) => id !== b.id)
                        : [...settings.skipped, b.id],
                    })
                  }
                />
                {b.name}
              </Label>
            ))}
          </fieldset>
          <div className="flex items-center gap-3">
            <Label htmlFor="present-interval">{t('setup.interval')}</Label>
            <Select
              value={String(settings.seconds)}
              onValueChange={(v) => {
                if (v) save({ ...settings, seconds: Number(v) })
              }}
            >
              <SelectTrigger id="present-interval" className="w-40">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {PRESENT_INTERVAL_CHOICES.map((s) => (
                  <SelectItem key={s} value={String(s)}>
                    {t('setup.seconds', { seconds: s })}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <ModalFooter
            status={chosen.length === 0 ? t('setup.pickOne') : undefined}
          >
            <Button
              type="button"
              variant="outline"
              onClick={() => setOpen(false)}
            >
              {t('setup.cancel')}
            </Button>
            <Button disabled={chosen.length === 0} onClick={start}>
              {t('setup.start')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
      {running && chosen.length > 0 ? (
        <PresentStage
          boards={chosen}
          seconds={settings.seconds}
          onExit={exit}
        />
      ) : null}
    </>
  )
}

// ref: 5840dd202067
