import { createContext, type ReactNode } from 'react'

export interface BreadcrumbSlot {
  // Header element the page trail is drawn into; null until it mounts.
  element: HTMLElement | null
  // The header already names the page, so the page trail is dropped.
  hidden: boolean
  renderProject: (projectId: string) => ReactNode
}

// Unset in Classic, where Breadcrumbs stay inline.
export const BreadcrumbSlotContext = createContext<BreadcrumbSlot | null>(null)

// ref: 0e6b5ff8678f
