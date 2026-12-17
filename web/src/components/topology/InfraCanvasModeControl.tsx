import { useRef } from 'react'
import type { KeyboardEvent } from 'react'
import {
  LockGlassIcon,
  LockOpenGlassIcon,
  MonitorGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import type { MapMode } from '../../hooks/useMapMode'

const MODES: readonly MapMode[] = ['edit', 'locked', 'wall']

const ICONS = {
  edit: LockOpenGlassIcon,
  locked: LockGlassIcon,
  wall: MonitorGlassIcon,
} as const

// Segmented radio group: arrow keys move and select, like a native radio set.
export function InfraCanvasModeControl({
  mode,
  readOnly,
  onChange,
}: {
  mode: MapMode
  readOnly: boolean
  onChange: (next: MapMode) => void
}) {
  const t = useUntypedNamespaceT('infraCanvas')
  const refs = useRef<Partial<Record<MapMode, HTMLButtonElement | null>>>({})
  const choices = readOnly ? MODES.filter((m) => m !== 'edit') : MODES

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    const step =
      e.key === 'ArrowRight' || e.key === 'ArrowDown'
        ? 1
        : e.key === 'ArrowLeft' || e.key === 'ArrowUp'
          ? -1
          : 0
    if (!step) return
    e.preventDefault()
    const at = choices.indexOf(mode)
    const next = choices[(at + step + choices.length) % choices.length]
    if (!next) return
    onChange(next)
    refs.current[next]?.focus()
  }

  return (
    <div
      role="radiogroup"
      aria-label={t('mapMode.label')}
      onKeyDown={onKeyDown}
      className="flex items-center gap-0.5"
    >
      {choices.map((m) => {
        const Icon = ICONS[m]
        const on = m === mode
        return (
          <Button
            key={m}
            ref={(el) => {
              refs.current[m] = el
            }}
            type="button"
            role="radio"
            aria-checked={on}
            tabIndex={on ? 0 : -1}
            variant={on ? 'secondary' : 'ghost'}
            size="icon-sm"
            className="max-sm:size-11"
            onClick={() => onChange(m)}
            aria-label={t(`mapMode.${m}`)}
            title={
              readOnly && m === 'locked'
                ? t('mapMode.readOnly')
                : t(`mapMode.${m}Hint`)
            }
          >
            <Icon className="size-4" aria-hidden="true" />
          </Button>
        )
      })}
    </div>
  )
}

// ref: 33f597305645
