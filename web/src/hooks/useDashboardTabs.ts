import { useCallback, useMemo, useState } from 'react'
import {
  DEFAULT_TAB_PREFS,
  START_TAB,
  defaultTab,
  hiddenTabs,
  hideTab,
  moveTab,
  normalizeTabPrefs,
  pickSelected,
  resolveTabs,
  shownTabs,
  showTab,
  type TabPrefs,
} from '../lib/dashboardTabs'

const TAB_KEY = 'dashboard.tab.v1'
const PREFS_KEY = 'dashboard.tabs.v1'

function loadPrefs(): TabPrefs {
  try {
    const raw = window.localStorage.getItem(PREFS_KEY)
    return normalizeTabPrefs(raw ? JSON.parse(raw) : null)
  } catch {
    return DEFAULT_TAB_PREFS
  }
}

function loadTab(): string | null {
  try {
    return window.localStorage.getItem(TAB_KEY)
  } catch {
    return null
  }
}

function store(key: string, value: string) {
  try {
    window.localStorage.setItem(key, value)
  } catch {
    // Storage can be blocked; the choice then lasts for this visit only.
  }
}

/** Tab order, hidden tabs and the selected tab (last choice, else a board with apps, else Start), kept in localStorage. */
export function useDashboardTabs(
  dashboardIds: string[],
  hasApps = false,
  onboarding = false,
) {
  const [prefs, setPrefs] = useState(loadPrefs)
  // Held raw so a saved dashboard tab survives the moment before the list loads.
  const [stored, setStored] = useState(loadTab)
  const idsKey = dashboardIds.join('\n')
  const all = useMemo(
    () => resolveTabs(prefs, idsKey ? idsKey.split('\n') : []),
    [prefs, idsKey],
  )
  const shown = useMemo(() => shownTabs(all, prefs), [all, prefs])
  const hidden = useMemo(() => hiddenTabs(all, prefs), [all, prefs])
  // While setting up, Start wins on load; a pick made this visit still sticks.
  const [chosen, setChosen] = useState(false)
  const selected =
    onboarding && !chosen && shown.includes(START_TAB)
      ? START_TAB
      : pickSelected(stored, shown, defaultTab(hasApps, shown))

  const select = useCallback((id: string) => {
    setChosen(true)
    setStored(id)
    store(TAB_KEY, id)
  }, [])
  const updatePrefs = useCallback((next: TabPrefs) => {
    setPrefs(next)
    store(PREFS_KEY, JSON.stringify(next))
  }, [])

  return {
    shown,
    hidden,
    selected,
    storedTab: stored ?? START_TAB,
    hasStored: stored !== null,
    select,
    hide: (id: string) => {
      updatePrefs(hideTab(prefs, id))
      if (id === selected) select(START_TAB)
    },
    show: (id: string) => {
      updatePrefs(showTab(prefs, id))
    },
    // Saved boards are not in the stored order until moved, so reorder the resolved list.
    move: (id: string, overId: string) => {
      updatePrefs(moveTab({ ...prefs, order: all }, id, all.indexOf(overId)))
    },
  }
}
