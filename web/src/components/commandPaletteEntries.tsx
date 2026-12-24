import * as React from 'react'
import type { RowDragProps } from '../hooks/usePinDrop'
import { useTranslation } from 'react-i18next'
import {
  BinaryTreeGlassIcon,
  GlobeGlassIcon,
  LayersGlassIcon,
  LockGlassIcon,
  RestoreGlassIcon,
  SearchGlassIcon,
  ServerGlassIcon,
  TagGlassIcon,
  XGlassIcon,
  ZapGlassIcon,
} from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { shortcutLabel } from '@/lib/platform'
import { fuzzyMatchIndices } from '@/lib/fuzzy'
import { spanIndices } from '@/lib/paletteGroups'
import type {
  InterpretationPart,
  InterpretationPartType,
  SearchSpan,
} from '@/queries/search'
import { kindIcon } from './paletteHitItems'
import { chipLabel, type Chip } from '@/lib/paletteQuery'
import type { PaletteItem } from './commandPaletteData'
import { TruncatedText } from '@/components/ui/TruncatedText'

function Highlighted({
  text,
  query,
  spans,
}: {
  text: string
  query: string
  spans?: SearchSpan[]
}) {
  const hit = spans
    ? spanIndices(spans)
    : new Set(fuzzyMatchIndices(query, text))
  if (hit.size === 0) return <>{text}</>
  const runs: { text: string; hit: boolean }[] = []
  Array.from(text).forEach((ch, i) => {
    const h = hit.has(i)
    const last = runs[runs.length - 1]
    if (last && last.hit === h) last.text += ch
    else runs.push({ text: ch, hit: h })
  })
  return (
    <>
      {runs.map((r, i) =>
        r.hit ? (
          <mark key={i} className="bg-transparent font-semibold text-primary">
            {r.text}
          </mark>
        ) : (
          r.text
        ),
      )}
    </>
  )
}

export function Kbd({ children }: { children: React.ReactNode }) {
  return (
    <kbd className="rounded border border-border bg-background px-1 font-mono text-xs leading-4 text-muted-foreground">
      {children}
    </kbd>
  )
}

export function ResultRow({
  item,
  optionId,
  active,
  query = '',
  onSelect,
  drag,
}: {
  item: PaletteItem
  query?: string
  optionId: string
  active: boolean
  onSelect: () => void
  /** Pointer handlers that make the row draggable onto the bubbles. */
  drag?: RowDragProps
}) {
  const ref = React.useRef<HTMLDivElement>(null)
  React.useEffect(() => {
    if (active) ref.current?.scrollIntoView?.({ block: 'nearest' })
  }, [active])

  return (
    <div
      ref={ref}
      id={optionId}
      role="option"
      aria-selected={active}
      data-active={active}
      tabIndex={-1}
      onClick={() => {
        if (drag?.takeClick()) return
        onSelect()
      }}
      onPointerDown={drag?.onPointerDown}
      onPointerMove={drag?.onPointerMove}
      onPointerUp={drag?.onPointerUp}
      onPointerCancel={drag?.onPointerCancel}
      className={cn(
        'flex w-full cursor-pointer items-center gap-3 rounded-xl px-3 py-2 text-start text-[15px] outline-none',
        active
          ? 'bg-foreground/10 text-foreground'
          : 'text-foreground/90 hover:bg-foreground/5',
      )}
    >
      <span className="flex size-6 shrink-0 items-center justify-center text-foreground/85 [&_svg]:size-6">
        {item.icon}
      </span>
      <span
        className={cn(
          'min-w-0',
          item.stacked ? 'flex flex-1 flex-col' : 'truncate',
        )}
      >
        <span className="truncate">
          <Highlighted
            text={item.label}
            query={query}
            spans={item.highlightSpans}
          />
        </span>
        {item.subtitle ? (
          <TruncatedText
            as="span"
            text={item.subtitle}
            className={cn(
              'truncate text-xs text-muted-foreground',
              item.stacked ? '' : 'ms-2',
            )}
          />
        ) : null}
      </span>
      {item.locked ? (
        <LockGlassIcon
          className="size-5 shrink-0 text-muted-foreground"
          aria-hidden="true"
        />
      ) : null}
      {item.badge ? (
        <span className="ms-auto shrink-0">{item.badge}</span>
      ) : null}
      {item.onRemove ? (
        <button
          type="button"
          tabIndex={-1}
          aria-label={item.removeLabel}
          onClick={(e) => {
            e.stopPropagation()
            item.onRemove?.()
          }}
          className={cn(
            'shrink-0 rounded p-0.5 text-muted-foreground hover:text-foreground',
            item.badge ? '' : 'ms-auto',
          )}
        >
          <XGlassIcon className="size-5" aria-hidden="true" />
        </button>
      ) : null}
      {active ? (
        <span
          className={cn(
            'flex items-center gap-1',
            item.badge || item.onRemove ? 'ms-2' : 'ms-auto',
          )}
          aria-hidden="true"
        >
          {item.secondaryHint ? (
            <span className="flex items-center gap-1 text-xs text-muted-foreground">
              <Kbd>Tab</Kbd>
              {item.secondaryHint}
            </span>
          ) : null}
          <Kbd>Enter</Kbd>
        </span>
      ) : item.hint ? (
        <span className="ms-auto flex gap-0.5" aria-hidden="true">
          {item.hint.map((k) => (
            <Kbd key={k}>{k}</Kbd>
          ))}
        </span>
      ) : null}
    </div>
  )
}

export function ChipBar({
  chips,
  onRemove,
}: {
  chips: readonly Chip[]
  onRemove: (chip: Chip) => void
}) {
  const { t } = useTranslation('palette')
  if (chips.length === 0) return null
  return (
    <ul
      aria-label={t('filtersLabel')}
      className="flex shrink-0 flex-wrap items-center gap-1"
    >
      {chips.map((chip) => (
        <li key={chipLabel(chip)}>
          <button
            type="button"
            aria-label={t('removeChip', { chip: chipLabel(chip) })}
            onClick={() => onRemove(chip)}
            className="flex items-center gap-1 rounded-full border border-border bg-muted px-2 py-0.5 text-xs text-foreground hover:bg-muted/60"
          >
            {chipLabel(chip)}
            <XGlassIcon className="size-4.5" aria-hidden="true" />
          </button>
        </li>
      ))}
    </ul>
  )
}

const PART_ICONS: Partial<Record<InterpretationPartType, React.ReactNode>> = {
  verb: <ZapGlassIcon size="1.4em" />,
  time: <RestoreGlassIcon size="1.4em" />,
  domain: <GlobeGlassIcon size="1.4em" />,
  app: <LayersGlassIcon size="1.4em" />,
  env: <BinaryTreeGlassIcon size="1.4em" />,
  tag: <TagGlassIcon size="1.4em" />,
  node: <ServerGlassIcon size="1.4em" />,
  text: <SearchGlassIcon size="1.4em" />,
}

const STATE_DOTS: Record<string, string> = {
  failed: 'bg-destructive',
  failing: 'bg-destructive',
  running: 'bg-success',
}

function partIcon(part: InterpretationPart): React.ReactNode {
  if (part.type === 'kind') return kindIcon(part.value)
  if (part.type === 'state') {
    const tone = STATE_DOTS[part.value] ?? 'bg-muted-foreground'
    return <span className={`size-2 rounded-full ${tone}`} />
  }
  return PART_ICONS[part.type]
}

/** How the server read the sentence; removing a chip reruns without that part. */
export function InterpretationBar({
  parts,
  chips,
  onRemove,
  context,
  onRemoveContext,
}: {
  parts: readonly InterpretationPart[]
  chips: readonly Chip[]
  onRemove: (without: string) => void
  /** "app:NAME" or "database:NAME" when the page supplied the target. */
  context?: string
  onRemoveContext: () => void
}) {
  const { t } = useTranslation('palette')
  // A typed scope already has its own chip in the input.
  const shown = parts.filter((p) => !chips.some((c) => c.key === p.type))
  const page = context?.slice(context.indexOf(':') + 1)
  if (shown.length === 0 && !page) return null
  return (
    <ul
      aria-label={t('interpretation.label')}
      className="flex shrink-0 flex-wrap items-center gap-1 px-3 pt-2"
    >
      {page ? (
        <li>
          <button
            type="button"
            aria-label={t('interpretation.removePage', { name: page })}
            title={t('interpretation.removePage', { name: page })}
            onClick={onRemoveContext}
            className="flex items-center gap-1 rounded-full border border-border bg-muted px-2 py-0.5 text-xs text-foreground outline-none hover:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring"
          >
            <span aria-hidden="true" className="flex items-center">
              <LayersGlassIcon size="1.4em" />
            </span>
            {t('interpretation.page', { name: page })}
            <XGlassIcon className="size-3.5" aria-hidden="true" />
          </button>
        </li>
      ) : null}
      {shown.map((part) => {
        const type = t(`interpretation.part.${part.type}`)
        const label = t('interpretation.remove', { type, value: part.value })
        return (
          <li key={`${part.type}:${part.value}`}>
            <button
              type="button"
              aria-label={label}
              title={label}
              onClick={() => onRemove(part.without)}
              className="flex items-center gap-1 rounded-full border border-border bg-muted px-2 py-0.5 text-xs text-foreground outline-none hover:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring"
            >
              <span aria-hidden="true" className="flex items-center">
                {partIcon(part)}
              </span>
              {part.value}
              <XGlassIcon className="size-3.5" aria-hidden="true" />
            </button>
          </li>
        )
      })}
    </ul>
  )
}

export function PaletteFooter({ children }: { children?: React.ReactNode }) {
  const { t } = useTranslation('palette')
  const hint = 'flex items-center gap-1 whitespace-nowrap'
  return (
    <div
      data-slot="command-palette-footer"
      className="flex shrink-0 items-center gap-x-4 overflow-hidden border-t border-border px-4 py-2 text-xs text-muted-foreground"
    >
      <div aria-hidden="true" className="hidden items-center gap-x-4 sm:flex">
        <span className={hint}>
          <Kbd>Up</Kbd>
          <Kbd>Down</Kbd>
          {t('footer.navigate')}
        </span>
        <span className={hint}>
          <Kbd>Enter</Kbd>
          {t('footer.select')}
        </span>
        <span className={hint}>
          <Kbd>Tab</Kbd>
          {t('footer.secondary')}
        </span>
        <span className={hint}>
          <Kbd>{shortcutLabel('alt', '1')}</Kbd>
          {t('footer.groups')}
        </span>
        <span className={hint}>
          <Kbd>Esc</Kbd>
          {t('footer.close')}
        </span>
      </div>
      {children ? <span className="ms-auto">{children}</span> : null}
    </div>
  )
}
