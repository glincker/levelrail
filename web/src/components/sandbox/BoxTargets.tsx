import type { ReactNode } from 'react'
import { BoxGlassIcon, CheckGlassIcon, PlusGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { formatDateTime } from '@/lib/formatDate'
import { cn } from '@/lib/utils'
import { NativeSelect } from '@/components/ui/native-select'
import { ProgressRing } from '@/components/ui/progress-ring'
import { selectableCardClass } from '@/components/ui/selectable-card'
import { type InstaboxBox } from '../../queries/instabox'
import { lifetime, lifetimeLabel } from './boxLifetime'
import { BoxStateBadge, SandboxBadge } from './SandboxBadge'

export const NEW_BOX = 'new'

interface TargetProps {
  boxes: InstaboxBox[]
  target: string
  onTarget: (id: string) => void
}

function Row({
  selected,
  onSelect,
  visual,
  children,
}: {
  selected: boolean
  onSelect: () => void
  visual: ReactNode
  children: ReactNode
}) {
  return (
    <li>
      <button
        type="button"
        aria-pressed={selected}
        onClick={onSelect}
        className={selectableCardClass(
          selected,
          'flex min-h-18 w-full items-center gap-3 rounded-element p-3 text-left text-sm',
        )}
      >
        <span className="relative flex size-8 shrink-0 items-center justify-center">
          {visual}
        </span>
        <span className="min-w-0 flex-1 space-y-1">{children}</span>
        {selected ? (
          <CheckGlassIcon
            aria-hidden="true"
            className="size-4 shrink-0 text-tone-accent"
          />
        ) : null}
      </button>
    </li>
  )
}

/** Where the next command runs. The last choice makes a box for it. */
export function TargetList({
  boxes,
  target,
  onTarget,
  now,
}: TargetProps & { now: number }) {
  const t = useUntypedNamespaceT('instabox')
  return (
    <ul aria-label={t('target.label')} className="space-y-2">
      {boxes.map((box) => {
        const life = lifetime(box, now)
        const label = lifetimeLabel(life, t)
        return (
          <Row
            key={box.id}
            selected={target === box.id}
            onSelect={() => {
              onTarget(box.id)
            }}
            visual={
              <>
                {life ? (
                  <ProgressRing
                    value={life.percent}
                    label={label}
                    display=""
                    className="size-8"
                  />
                ) : null}
                <BoxGlassIcon
                  aria-hidden="true"
                  className={cn(
                    'absolute size-4',
                    box.state === 'running'
                      ? 'text-tone-success'
                      : 'text-muted-foreground',
                  )}
                />
              </>
            }
          >
            <span className="block font-medium break-words">{box.name}</span>
            <span className="flex flex-wrap items-center gap-x-2 gap-y-1">
              <BoxStateBadge state={box.state} />
              {life ? (
                <span
                  className="text-xs text-muted-foreground tabular-nums"
                  title={formatDateTime(box.delete_at)}
                >
                  {label}
                </span>
              ) : null}
              {box.managed ? null : (
                <SandboxBadge kind="unmanaged" label={t('unmanaged')} />
              )}
            </span>
          </Row>
        )
      })}
      <Row
        selected={target === NEW_BOX}
        onSelect={() => {
          onTarget(NEW_BOX)
        }}
        visual={
          <span className="flex size-8 items-center justify-center rounded-element bg-tone-accent-soft text-tone-accent">
            <PlusGlassIcon aria-hidden="true" className="size-4" />
          </span>
        }
      >
        <span className="block font-medium">{t('target.new')}</span>
        <span className="block text-xs text-pretty text-muted-foreground">
          {t('target.newHint')}
        </span>
      </Row>
    </ul>
  )
}

/** The same choice as one full-width control, for narrow containers. */
export function TargetPicker({
  boxes,
  target,
  onTarget,
  gone,
}: TargetProps & { gone: string | null }) {
  const t = useUntypedNamespaceT('instabox')
  return (
    <NativeSelect
      aria-label={t('target.label')}
      className="w-full"
      value={target}
      onChange={(e) => {
        onTarget(e.target.value)
      }}
    >
      <option value={NEW_BOX}>{t('target.new')}</option>
      {gone === null ? null : <option value={target}>{gone}</option>}
      {boxes.map((box) => (
        <option key={box.id} value={box.id}>
          {`${box.name} (${box.state})`}
        </option>
      ))}
    </NativeSelect>
  )
}

// ref: 244a390dbe4a
