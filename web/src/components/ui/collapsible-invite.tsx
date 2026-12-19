import { useId, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ChevronDownGlassIcon,
  MinusGlassIcon,
  PlusGlassIcon,
} from '@thesvg/ui-react'
import { BrandIcon, type BrandIconName } from '@/components/BrandIcon'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

function readCollapsed(key: string): boolean {
  try {
    return window.localStorage.getItem(key) === '1'
  } catch {
    return false
  }
}

function writeCollapsed(key: string, collapsed: boolean): void {
  try {
    window.localStorage.setItem(key, collapsed ? '1' : '0')
  } catch {
    // Storage unavailable: the state lasts until reload.
  }
}

export interface CollapsibleInviteProps {
  /** Brand marks shown as discs in the collapsed pill; the first three are used. */
  logos: readonly BrandIconName[]
  /** Leading glyph of the pill, e.g. a small orbit mark. */
  glyph: ReactNode
  label: string
  /** The pill keeps this action one click away so the page is never a dead end. */
  primary: { label: string; onClick: () => void }
  /** Stable localStorage key; the collapsed state is remembered per browser. */
  storageKey: string
  /** The expanded panel body. */
  children: ReactNode
  className?: string
}

// An invitation that minimizes into a pill instead of vanishing. Both views stay mounted
// (hidden) so aria-controls always points at a real element.
export function CollapsibleInvite({
  logos,
  glyph,
  label,
  primary,
  storageKey,
  children,
  className,
}: CollapsibleInviteProps) {
  const { t } = useTranslation('common')
  const panelId = useId()
  const [collapsed, setCollapsed] = useState(() => readCollapsed(storageKey))
  const set = (next: boolean) => {
    setCollapsed(next)
    writeCollapsed(storageKey, next)
  }
  return (
    <div className={className}>
      <div
        id={panelId}
        hidden={collapsed}
        className="relative motion-safe:animate-in motion-safe:duration-200 motion-safe:fade-in-0 motion-safe:zoom-in-95"
      >
        <span className="absolute top-1 right-1 z-10">
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={t('invite.minimize')}
            aria-expanded={!collapsed}
            aria-controls={panelId}
            onClick={() => set(true)}
          >
            <MinusGlassIcon size="1.4em" aria-hidden="true" />
          </Button>
        </span>
        {children}
      </div>
      <div
        hidden={!collapsed}
        className={cn(
          'flex h-10 w-fit max-w-full items-center gap-1 rounded-full bg-card pr-1 shadow-(--glinr-elev-1)',
          'motion-safe:animate-in motion-safe:duration-200 motion-safe:fade-in-0 motion-safe:zoom-in-95',
        )}
      >
        <button
          type="button"
          aria-label={`${t('invite.expand')}: ${label}`}
          aria-expanded={!collapsed}
          aria-controls={panelId}
          onClick={() => set(false)}
          className="flex h-10 min-w-0 items-center gap-2 rounded-full pr-2 pl-2 text-sm text-foreground outline-none focus-visible:ring-2 focus-visible:ring-state-accent motion-reduce:transition-none"
        >
          <span aria-hidden="true" className="grid size-6 place-items-center">
            {glyph}
          </span>
          <span aria-hidden="true" className="flex -space-x-1.5">
            {logos.slice(0, 3).map((name) => (
              <span
                key={name}
                className="grid size-6 place-items-center rounded-full bg-card shadow-(--glinr-elev-2)"
              >
                <BrandIcon name={name} className="size-3.5" />
              </span>
            ))}
          </span>
          <span className="truncate">{label}</span>
          <ChevronDownGlassIcon
            aria-hidden="true"
            className="size-4 shrink-0 text-muted-foreground"
          />
        </button>
        <Button
          type="button"
          size="icon-sm"
          aria-label={primary.label}
          aria-haspopup="dialog"
          onClick={primary.onClick}
        >
          <PlusGlassIcon size="1.4em" aria-hidden="true" />
        </Button>
      </div>
    </div>
  )
}
