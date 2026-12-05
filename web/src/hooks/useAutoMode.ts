import { useQueryClient } from '@tanstack/react-query'
import { writeNavRaw } from '@/components/shell/useNavPrefs'
import { setLocalMode } from '@/hooks/useUiMode'
import {
  UI_MODE_AUTO_STORAGE_KEY,
  UI_MODE_AUTO_UNDONE_STORAGE_KEY,
  type AutoApplied,
} from '@/lib/modeDetect'
import { NAV_PREFS_STORAGE_KEY } from '@/lib/navConfig'
import { EMPTY_NAV_PREFS } from '@/lib/navPrefs'
import {
  UI_MODE_DISMISSED_STORAGE_KEY,
  UI_MODE_USER_STORAGE_KEY,
  navDefaultsToApply,
  storedNavRaw,
  type UiMode,
} from '@/lib/uiMode'
import {
  deleteServerUiMode,
  putServerUiMode,
  serverUiModeKey,
} from '@/queries/uiModeSync'

/**
 * The automatic apply stays reversible on purpose: only this account's mode and
 * the sidebar defaults, never instance settings or new dashboards.
 */
export function useAutoMode() {
  const queryClient = useQueryClient()

  async function apply(mode: UiMode) {
    const nav = storedNavRaw()
    const hidden = navDefaultsToApply(mode, nav)
    const record: AutoApplied = { nav, wroteNav: hidden !== null }
    setLocalMode(UI_MODE_AUTO_STORAGE_KEY, JSON.stringify(record))
    setLocalMode(UI_MODE_USER_STORAGE_KEY, mode)
    if (hidden !== null) {
      writeNavRaw(
        NAV_PREFS_STORAGE_KEY,
        JSON.stringify({ ...EMPTY_NAV_PREFS, hiddenGroups: hidden }),
      )
    }
    const saved = await putServerUiMode(mode).then(
      () => true,
      () => false,
    )
    if (saved)
      queryClient.setQueryData(serverUiModeKey, { available: true, mode })
  }

  async function undo(record: AutoApplied) {
    setLocalMode(UI_MODE_AUTO_UNDONE_STORAGE_KEY, '1')
    setLocalMode(UI_MODE_AUTO_STORAGE_KEY, null)
    await deleteServerUiMode().catch(() => undefined)
    // Cleared before the query data, or the sync hook would upload the old choice again.
    setLocalMode(UI_MODE_USER_STORAGE_KEY, null)
    queryClient.setQueryData(serverUiModeKey, { available: true, mode: null })
    if (record.wroteNav) writeNavRaw(NAV_PREFS_STORAGE_KEY, record.nav)
  }

  function keep() {
    setLocalMode(UI_MODE_AUTO_STORAGE_KEY, null)
    setLocalMode(UI_MODE_DISMISSED_STORAGE_KEY, '1')
  }

  return { apply, undo, keep }
}

// ref: 590480a911c6
