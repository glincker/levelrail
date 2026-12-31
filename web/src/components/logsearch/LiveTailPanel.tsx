import { useEffect, useMemo, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { XGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { logTone } from '@/lib/logTone'
import { formatTime } from '@/lib/formatDate'
import { LoadError } from '../LoadError'
import { Button } from '../ui/button'
import { Card } from '../ui/card'
import { Input } from '../ui/input'
import { NativeSelect } from '../ui/native-select'
import { useAppListOptional } from '../../queries/apps'
import {
  MAX_TAIL_APPS,
  useLiveTail,
  type TailLine,
} from '../../hooks/useLiveTail'

const COLORS = [
  'text-(--chart-series-1)',
  'text-(--chart-series-2)',
  'text-(--chart-series-3)',
  'text-(--chart-series-6)',
  'text-(--chart-series-5)',
  'text-(--chart-series-4)',
]
// Closer than this to the end counts as following along.
const BOTTOM_SLACK_PX = 24

interface Picked {
  app: string
  /** Keeps an app's colour when another one is removed. */
  slot: number
}

function freeSlot(picked: Picked[]): number {
  let slot = 0
  while (picked.some((p) => p.slot === slot)) slot += 1
  return slot
}

/** Live logs of several apps in one view. */
export default function LiveTailPanel() {
  const { t } = useTranslation('liveTail')
  const appList = useAppListOptional()
  const [picked, setPicked] = useState<Picked[]>([])
  const [filter, setFilter] = useState('')
  const [frozen, setFrozen] = useState<TailLine[] | null>(null)
  const apps = useMemo(() => picked.map((p) => p.app), [picked])
  const { lines, states, forget, retry } = useLiveTail(apps)
  const boxRef = useRef<HTMLDivElement>(null)
  const atBottom = useRef(true)

  const names = (appList.data ?? []).map((a) => a.name)
  const available = names.filter((n) => !apps.includes(n))
  const full = picked.length >= MAX_TAIL_APPS
  const colorOf = new Map(
    picked.map((p) => [p.app, COLORS[p.slot % COLORS.length]]),
  )

  const needle = filter.trim().toLowerCase()
  const visible = useMemo(
    () =>
      (frozen ?? lines).filter(
        (l) =>
          apps.includes(l.app) &&
          (needle === '' || l.line.toLowerCase().includes(needle)),
      ),
    [frozen, lines, apps, needle],
  )
  const lastFrozen = frozen?.reduce((max, l) => Math.max(max, l.id), -1)
  const waiting =
    lastFrozen === undefined ? 0 : lines.filter((l) => l.id > lastFrozen).length

  useEffect(() => {
    const box = boxRef.current
    if (box && atBottom.current && frozen === null) {
      box.scrollTop = box.scrollHeight
    }
  }, [visible, frozen])

  return (
    <Card className="gap-0 pb-0">
      {appList.isError && !appList.data ? (
        <div className="px-(--card-spacing) py-2">
          <LoadError
            error={appList.error}
            onRetry={() => {
              void appList.refetch()
            }}
          />
        </div>
      ) : null}
      <div className="flex flex-wrap items-center gap-2 border-b border-border/50 px-(--card-spacing) py-2">
        <NativeSelect
          value=""
          disabled={full || available.length === 0}
          aria-label={t('addApp')}
          onChange={(e) => {
            const app = e.target.value
            if (app) setPicked((p) => [...p, { app, slot: freeSlot(p) }])
          }}
        >
          <option value="">
            {full ? t('full', { count: MAX_TAIL_APPS }) : t('addApp')}
          </option>
          {available.map((n) => (
            <option key={n} value={n}>
              {n}
            </option>
          ))}
        </NativeSelect>
        <Input
          className="max-w-xs"
          value={filter}
          placeholder={t('filter')}
          aria-label={t('filter')}
          onChange={(e) => {
            setFilter(e.target.value)
          }}
        />
        <Button
          type="button"
          variant="outline"
          aria-pressed={frozen !== null}
          disabled={picked.length === 0}
          onClick={() => {
            if (frozen) atBottom.current = true
            setFrozen(frozen ? null : lines)
          }}
        >
          {frozen ? t('resume', { count: waiting }) : t('pause')}
        </Button>
      </div>

      {picked.length > 0 ? (
        <ul className="flex flex-wrap items-center gap-2 border-b border-border/50 px-(--card-spacing) py-2 text-xs">
          {picked.map(({ app }) => {
            const state = states[app] ?? 'connecting'
            return (
              <li
                key={app}
                className="inline-flex items-center gap-1.5 rounded-md border border-border px-2 py-0.5"
              >
                <span className={cn('font-semibold', colorOf.get(app))}>
                  {app}
                </span>
                <span
                  className={
                    state === 'closed'
                      ? 'text-destructive'
                      : 'text-muted-foreground'
                  }
                >
                  {t(`state.${state}`)}
                </span>
                {state === 'closed' ? (
                  <Button
                    type="button"
                    size="sm"
                    variant="outline"
                    onClick={() => {
                      retry(app)
                    }}
                  >
                    {t('retry')}
                  </Button>
                ) : null}
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  aria-label={t('remove', { app })}
                  onClick={() => {
                    setPicked((p) => p.filter((x) => x.app !== app))
                    forget(app)
                  }}
                >
                  <XGlassIcon className="size-4" aria-hidden="true" />
                </Button>
              </li>
            )
          })}
        </ul>
      ) : null}

      <div
        ref={boxRef}
        role="log"
        aria-live="off"
        aria-label={t('label')}
        tabIndex={0}
        className="h-[32rem] overflow-auto px-(--card-spacing) py-2 font-mono text-xs"
        onScroll={(e) => {
          const el = e.currentTarget
          atBottom.current =
            el.scrollHeight - el.scrollTop - el.clientHeight < BOTTOM_SLACK_PX
        }}
      >
        {visible.length === 0 ? (
          <p className="py-8 text-center font-sans text-sm text-muted-foreground">
            {picked.length === 0
              ? t('empty', { count: MAX_TAIL_APPS })
              : needle
                ? t('noMatch')
                : t('waiting')}
          </p>
        ) : (
          visible.map((l) => {
            const tone = logTone(l.stream, l.line)
            return (
              <div key={l.id} className="flex gap-3 py-0.5">
                <span className="shrink-0 text-muted-foreground tabular-nums">
                  {formatTime(l.at)}
                </span>
                <span
                  className={cn('shrink-0 font-semibold', colorOf.get(l.app))}
                >
                  {l.app}
                </span>
                <span
                  className={cn(
                    'min-w-0 break-all whitespace-pre-wrap',
                    tone === 'error' && 'text-destructive',
                    tone === 'warning' && 'text-tone-warning',
                    tone === 'system' && 'text-muted-foreground italic',
                  )}
                >
                  {l.line}
                </span>
              </div>
            )
          })
        )}
      </div>
    </Card>
  )
}
