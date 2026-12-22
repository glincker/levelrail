import { memo, useCallback, useLayoutEffect, useRef } from 'react'
import type { KeyboardEvent, PointerEvent } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ChevronDownGlassIcon,
  CircleXGlassIcon,
  FolderGlassIcon,
} from '@thesvg/ui-react'
import { TONE } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import { coarseRectHeight } from '../../lib/canvasHitArea'
import {
  GROUP_HEADER,
  LOD_COMPACT_SCALE,
  type CanvasHealth,
  type GroupFrame,
} from '../../lib/infraCanvasLayout'
import { ClipReveal } from '@/components/ui/ClipReveal'

const DOT: Record<CanvasHealth, string> = {
  healthy: TONE.success.solid,
  deploying: TONE.warning.solid,
  failed: TONE.danger.solid,
  idle: TONE.neutral.solid,
  asleep: TONE.neutral.solid,
}

const stop = (e: PointerEvent) => e.stopPropagation()

interface Props {
  frames: GroupFrame[]
  scale: number
  onToggle: (id: string) => void
  highlightId?: string | null
}

// Open groups: a hairline frame behind the nodes with a clickable header.
// Collapsed groups: one node-sized card. Both live in the transformed layer.
function InfraCanvasGroupsBase({
  frames,
  scale,
  onToggle,
  highlightId = null,
}: Props) {
  const { t } = useTranslation('infraCanvas')
  const labels = scale >= LOD_COMPACT_SCALE
  const open = frames.filter((f) => !f.collapsed)
  const shut = frames.filter((f) => f.collapsed)
  // The control remounts when a group folds or opens, so focus follows its id.
  const refocus = useRef<string | null>(null)
  const toggle = useCallback(
    (id: string) => {
      refocus.current = id
      onToggle(id)
    },
    [onToggle],
  )
  useLayoutEffect(() => {
    const id = refocus.current
    if (id === null) return
    refocus.current = null
    for (const el of document.querySelectorAll<HTMLElement>('[data-group-id]'))
      if (el.dataset.groupId === id) {
        el.focus()
        return
      }
  }, [frames])
  const onKey = (id: string) => (e: KeyboardEvent) => {
    if (e.key !== 'Enter' && e.key !== ' ') return
    e.preventDefault()
    toggle(id)
  }
  return (
    <>
      <svg
        className="absolute left-0 top-0 overflow-visible"
        width="1"
        height="1"
      >
        {open.map((f) => {
          const members = t('group.members', { count: f.count })
          return (
            <g key={f.id}>
              <rect
                x={f.rect.x}
                y={f.rect.y}
                width={f.rect.width}
                height={f.rect.height}
                rx={12}
                aria-hidden="true"
                className={cn(
                  'pointer-events-none fill-muted/50 dark:fill-muted/20',
                  f.id === highlightId
                    ? 'stroke-primary'
                    : 'stroke-muted-foreground',
                )}
              />
              <g
                role="button"
                data-group-id={f.id}
                tabIndex={0}
                aria-expanded="true"
                aria-label={t('group.collapse', { name: f.name })}
                onPointerDown={stop}
                onClick={() => toggle(f.id)}
                onKeyDown={onKey(f.id)}
                className="cursor-pointer outline-none hover:[&>svg]:text-foreground focus-visible:[&>rect]:stroke-ring"
              >
                <rect
                  x={f.rect.x}
                  y={f.rect.y}
                  width={f.rect.width}
                  height={GROUP_HEADER}
                  rx={12}
                  className={cn(
                    'fill-transparent stroke-transparent',
                    coarseRectHeight(GROUP_HEADER),
                  )}
                />
                <ChevronDownGlassIcon
                  x={f.rect.x + 10}
                  y={f.rect.y + GROUP_HEADER / 2 - 8}
                  width={16}
                  height={16}
                  aria-hidden="true"
                  className="text-muted-foreground"
                />
                {labels ? (
                  <text
                    x={f.rect.x + 32}
                    y={f.rect.y + GROUP_HEADER / 2}
                    dominantBaseline="middle"
                    className="fill-foreground text-sm font-medium"
                  >
                    {f.name}
                    <tspan className="fill-muted-foreground text-xs font-normal">
                      {`  ${members}`}
                    </tspan>
                  </text>
                ) : null}
              </g>
            </g>
          )
        })}
      </svg>
      {shut.map((f) => (
        <button
          key={f.id}
          type="button"
          data-group-id={f.id}
          aria-expanded="false"
          aria-label={t('group.expand', {
            name: f.name,
            members: t('group.members', { count: f.count }),
            status: t(`status.${f.health}`),
          })}
          onPointerDown={stop}
          onClick={() => toggle(f.id)}
          // World coordinates are dynamic per card, same as the node cards.
          style={{
            width: f.rect.width,
            height: f.rect.height,
            transform: `translate3d(${f.rect.x}px, ${f.rect.y}px, 0)`,
          }}
          className={cn(
            TONE.neutral.border,
            TONE.neutral.soft,
            'absolute left-0 top-0 flex cursor-pointer select-none items-center gap-2.5 rounded-lg border border-dashed shadow-sm px-3 text-left text-sm hover:border-muted-foreground/60 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
          )}
        >
          <FolderGlassIcon
            className="size-5 shrink-0 text-muted-foreground"
            aria-hidden="true"
          />
          {labels ? (
            <span className="min-w-0 flex-1">
              <span className="block truncate font-medium text-foreground">
                <ClipReveal text={f.name} />
                {f.name}
              </span>
              <span
                className="block truncate text-xs text-muted-foreground"
                title={t('group.members', { count: f.count })}
              >
                {t('group.members', { count: f.count })}
              </span>
            </span>
          ) : null}
          {f.health === 'failed' ? (
            <CircleXGlassIcon
              className={cn('size-4 shrink-0', TONE.danger.text)}
              aria-hidden="true"
            />
          ) : (
            <span
              className={cn('size-2.5 shrink-0 rounded-full', DOT[f.health])}
              aria-hidden="true"
            />
          )}
        </button>
      ))}
    </>
  )
}

export const InfraCanvasGroups = memo(InfraCanvasGroupsBase)

// ref: 92f9b3b55a72
