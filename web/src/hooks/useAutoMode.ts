import { useQueryClient } from '@tanstack/react-query'
import {
  UI_MODE_AUTO_STORAGE_KEY,
  UI_MODE_AUTO_UNDONE_STORAGE_KEY,
} from '@/lib/modeDetect'
import {
  UI_MODE_DISMISSED_STORAGE_KEY,
  UI_MODE_USER_STORAGE_KEY,
} from '@/lib/uiMode'
import { writeRaw } from '@/lib/usage/localStore'
import type { UsageMode } from '@/lib/usage/modes'
import {
  deleteServerUiMode,
  putServerUiMode,
  serverUiModeKey,
} from '@/queries/uiModeSync'

/**
 * The automatic apply stays reversible on purpose: only this account's mode,
 * never instance settings.
 */
export function useAutoMode() {
  const queryClient = useQueryClient()

  async function apply(mode: UsageMode) {
    writeRaw(UI_MODE_AUTO_STORAGE_KEY, '1')
    writeRaw(UI_MODE_USER_STORAGE_KEY, mode)
    const saved = await putServerUiMode(mode).then(
      () => true,
      () => false,
    )
    if (saved)
      queryClient.setQueryData(serverUiModeKey, { available: true, mode })
  }

  async function undo() {
    writeRaw(UI_MODE_AUTO_UNDONE_STORAGE_KEY, '1')
    writeRaw(UI_MODE_AUTO_STORAGE_KEY, null)
    await deleteServerUiMode().catch(() => undefined)
    // Cleared before the query data, or the sync hook would upload the old choice again.
    writeRaw(UI_MODE_USER_STORAGE_KEY, null)
    queryClient.setQueryData(serverUiModeKey, { available: true, mode: null })
  }

  function keep() {
    writeRaw(UI_MODE_AUTO_STORAGE_KEY, null)
    writeRaw(UI_MODE_DISMISSED_STORAGE_KEY, '1')
  }

  return { apply, undo, keep }
}

// ref: 590480a911c6
