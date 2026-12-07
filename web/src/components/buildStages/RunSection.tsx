import { ChevronDownGlassIcon, ChevronRightGlassIcon } from '@thesvg/ui-react'
import { useState, type ReactNode } from 'react'
import {
  readSectionOpen,
  sectionDomId,
  sectionFromHash,
  writeSectionOpen,
  type RunSectionId,
} from '../../lib/runSections'

/** One collapsible block of the run page; open state is remembered. */
export function RunSection({
  id,
  title,
  chip,
  defaultOpen = true,
  children,
}: {
  id: RunSectionId
  title: string
  chip?: ReactNode
  defaultOpen?: boolean
  children: ReactNode
}) {
  const [open, setOpen] = useState(() => {
    const fromHash =
      typeof window !== 'undefined' && sectionFromHash(window.location.hash)
    return fromHash === id ? true : readSectionOpen(id, defaultOpen)
  })
  const toggle = () => {
    setOpen((prev) => {
      writeSectionOpen(id, !prev)
      return !prev
    })
  }
  const Caret = open ? ChevronDownGlassIcon : ChevronRightGlassIcon
  const bodyId = `${sectionDomId(id)}-body`

  return (
    <section
      id={sectionDomId(id)}
      aria-label={title}
      className="rounded-lg border border-border bg-card"
    >
      <h2 className="m-0">
        <button
          type="button"
          aria-expanded={open}
          aria-controls={bodyId}
          onClick={toggle}
          className="flex w-full items-center gap-2 rounded-lg px-4 py-3 text-left focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
        >
          <Caret
            className="size-4 shrink-0 text-muted-foreground"
            aria-hidden="true"
          />
          <span className="text-sm font-semibold text-foreground">{title}</span>
          {chip ? (
            <span className="ml-auto text-xs text-muted-foreground">
              {chip}
            </span>
          ) : null}
        </button>
      </h2>
      {open ? (
        <div id={bodyId} className="space-y-4 px-4 pb-4">
          {children}
        </div>
      ) : null}
    </section>
  )
}
