import { useState } from 'react'
import { useAuthUsername } from '../../hooks/useAuthUsername'
import { loadTablePrefs, saveTablePrefs } from '../../lib/tablePrefs'

export const SECTIONS = [
  'summary',
  'maps',
  'unassigned',
  'newTile',
  'activity',
] as const
export type Section = (typeof SECTIONS)[number]
export type Visible = Record<Section, boolean>

/** Which optional parts of the page this user wants to see. */
export function useSectionPrefs() {
  const id = `projects-view.${useAuthUsername() ?? ''}`
  const [, setVersion] = useState(0)
  const stored = loadTablePrefs(id).columns
  const visible = Object.fromEntries(
    SECTIONS.map((s) => [s, stored[s] ?? true]),
  ) as Visible
  const toggle = (s: Section) => {
    saveTablePrefs(id, { columns: { ...stored, [s]: !visible[s] } })
    setVersion((v) => v + 1)
  }
  return { visible, toggle }
}

// ref: 641c3a17c6d8
