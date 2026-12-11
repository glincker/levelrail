import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from '@/components/ui/toast'
import {
  UI_MODE_DISMISSED_STORAGE_KEY,
  UI_MODE_KEY,
  UI_MODE_SETTING_KEYS,
  UI_MODE_USER_STORAGE_KEY,
  settingsToApply,
} from '@/lib/uiMode'
import { writeRaw } from '@/lib/usage/localStore'
import type { UsageMode } from '@/lib/usage/modes'
import {
  useRuntimeSettings,
  useSetRuntimeSetting,
} from '@/queries/runtimeSettings'
import {
  deleteServerUiMode,
  putServerUiMode,
  serverUiModeKey,
} from '@/queries/uiModeSync'

/** Saves a chosen mode, for everyone or for this account. Only ordering changes. */
export function useApplyMode(onDone: () => void) {
  const { t } = useTranslation('dashboard')
  const settings = useRuntimeSettings(UI_MODE_SETTING_KEYS)
  const setSetting = useSetRuntimeSetting()
  const queryClient = useQueryClient()
  const [busy, setBusy] = useState(false)

  const sources: Record<string, string | undefined> = {}
  for (const s of settings.data?.settings ?? []) sources[s.key] = s.source

  async function apply(mode: UsageMode, everyone: boolean) {
    setBusy(true)
    try {
      if (everyone) {
        await setSetting.mutateAsync({ key: UI_MODE_KEY, value: mode })
        writeRaw(UI_MODE_USER_STORAGE_KEY, null)
        await deleteServerUiMode().catch(() => undefined)
        queryClient.setQueryData(serverUiModeKey, {
          available: true,
          mode: null,
        })
        for (const [key, value] of Object.entries(
          settingsToApply(mode, sources),
        )) {
          await setSetting.mutateAsync({ key, value })
        }
      } else {
        writeRaw(UI_MODE_USER_STORAGE_KEY, mode)
        // The local copy already applies; a failed server write only limits the sync.
        const saved = await putServerUiMode(mode).then(
          () => true,
          () => false,
        )
        if (saved) {
          queryClient.setQueryData(serverUiModeKey, { available: true, mode })
        }
      }
      writeRaw(UI_MODE_DISMISSED_STORAGE_KEY, '1')
      toast.add({ title: t('mode.applied'), type: 'success' })
      onDone()
    } catch (e) {
      toast.add({
        title: t('mode.failed'),
        description: e instanceof Error ? e.message : undefined,
        type: 'error',
      })
    } finally {
      setBusy(false)
    }
  }

  return { apply, busy, sources }
}
// ref: 2e8c05353c93
