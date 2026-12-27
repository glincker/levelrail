import { useCallback, useId, useState, type ReactNode } from 'react'
import { ChevronDownGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'

const PREFIX = 'glinr-disclosure:'

function readStored(key: string | undefined, fallback: boolean): boolean {
  if (!key) return fallback
  try {
    const v = window.sessionStorage.getItem(PREFIX + key)
    return v === null ? fallback : v === '1'
  } catch {
    return fallback
  }
}

/** useDisclosure holds open state; with `persistKey` it survives reloads of the tab via sessionStorage. */
export function useDisclosure(defaultOpen = false, persistKey?: string) {
  const [open, setOpen] = useState(() => readStored(persistKey, defaultOpen))
  const toggle = useCallback(() => {
    setOpen((prev) => {
      const next = !prev
      if (persistKey) {
        try {
          window.sessionStorage.setItem(PREFIX + persistKey, next ? '1' : '0')
        } catch {
          // Private mode: the state just stays in memory.
        }
      }
      return next
    })
  }, [persistKey])
  return { open, toggle }
}

/** DisclosurePanel animates height with a grid row, and skips the motion under prefers-reduced-motion. */
export function DisclosurePanel({
  id,
  open,
  children,
}: {
  id: string
  open: boolean
  children: ReactNode
}) {
  return (
    <div
      id={id}
      aria-hidden={!open}
      inert={!open}
      className={cn(
        'grid transition-[grid-template-rows] duration-200 motion-reduce:transition-none',
        open ? 'grid-rows-[1fr]' : 'grid-rows-[0fr]',
      )}
    >
      <div className="min-h-0 overflow-hidden">{children}</div>
    </div>
  )
}

/** InlineDisclosure is a button row (aria-expanded) that reveals children below. `persistKey` stores the open state per tab. */
export function InlineDisclosure({
  summary,
  children,
  defaultOpen = false,
  persistKey,
  lazy = false,
  className,
}: {
  summary: ReactNode
  children: ReactNode
  defaultOpen?: boolean
  persistKey?: string
  /** Mount children on first open, so their requests wait until asked for. */
  lazy?: boolean
  className?: string
}) {
  const panelId = useId()
  const { open, toggle } = useDisclosure(defaultOpen, persistKey)
  const [opened, setOpened] = useState(open)
  if (open && !opened) setOpened(true)
  return (
    <div data-slot="inline-disclosure" className={className}>
      <button
        type="button"
        aria-expanded={open}
        aria-controls={panelId}
        onClick={toggle}
        className="flex items-center gap-1.5 rounded-md text-sm text-muted-foreground outline-none transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring"
      >
        <ChevronDownGlassIcon
          aria-hidden="true"
          className={cn(
            'size-4 transition-transform motion-reduce:transition-none',
            !open && '-rotate-90',
          )}
        />
        {summary}
      </button>
      <DisclosurePanel id={panelId} open={open}>
        <div className="pt-2">{!lazy || opened ? children : null}</div>
      </DisclosurePanel>
    </div>
  )
}
