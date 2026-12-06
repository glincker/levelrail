import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import { toast } from '@/components/ui/toast'
import { writeNavRaw } from '@/components/shell/useNavPrefs'
import { setLocalMode } from '@/hooks/useUiMode'
import { NAV_PREFS_STORAGE_KEY } from '@/lib/navConfig'
import { EMPTY_NAV_PREFS } from '@/lib/navPrefs'
import {
  UI_MODE_DISMISSED_STORAGE_KEY,
  UI_MODE_KEY,
  UI_MODE_SETTING_KEYS,
  UI_MODE_USER_STORAGE_KEY,
  modeDiff,
  storedNavRaw,
  type UiMode,
} from '@/lib/uiMode'
import {
  useRuntimeSettings,
  useSetRuntimeSetting,
} from '@/queries/runtimeSettings'
import {
  deleteServerUiMode,
  putServerUiMode,
  serverUiModeKey,
} from '@/queries/uiModeSync'
import {
  useCreateDashboard,
  useDashboardTemplates,
  useDashboards,
} from '@/queries/customDashboards'

/** Applies a chosen mode: the choice itself, nav and setting defaults, and its dashboard pack. */
export function useApplyMode(onDone: () => void) {
  const { t } = useTranslation('dashboard')
  const navigate = useNavigate()
  const settings = useRuntimeSettings(UI_MODE_SETTING_KEYS)
  const templates = useDashboardTemplates()
  const boards = useDashboards()
  const setSetting = useSetRuntimeSetting()
  const create = useCreateDashboard()
  const queryClient = useQueryClient()
  const [busy, setBusy] = useState(false)

  const sources: Record<string, string | undefined> = {}
  for (const s of settings.data?.settings ?? []) sources[s.key] = s.source

  async function apply(mode: UiMode, everyone: boolean) {
    setBusy(true)
    try {
      const diff = modeDiff(mode, storedNavRaw(), sources)
      if (everyone) {
        await setSetting.mutateAsync({ key: UI_MODE_KEY, value: mode })
        setLocalMode(UI_MODE_USER_STORAGE_KEY, null)
        await deleteServerUiMode().catch(() => undefined)
        queryClient.setQueryData(serverUiModeKey, {
          available: true,
          mode: null,
        })
      } else {
        setLocalMode(UI_MODE_USER_STORAGE_KEY, mode)
        // The local copy already applies; a failed server write only limits the sync.
        const saved = await putServerUiMode(mode).then(
          () => true,
          () => false,
        )
        if (saved) {
          queryClient.setQueryData(serverUiModeKey, { available: true, mode })
        }
      }
      setLocalMode(UI_MODE_DISMISSED_STORAGE_KEY, '1')
      if (diff.hiddenGroups !== null) {
        writeNavRaw(
          NAV_PREFS_STORAGE_KEY,
          JSON.stringify({
            ...EMPTY_NAV_PREFS,
            hiddenGroups: diff.hiddenGroups,
          }),
        )
      }
      for (const [key, value] of Object.entries(diff.settings)) {
        await setSetting.mutateAsync({ key, value })
      }
      const tpl = templates.data?.find((x) => x.key === diff.pack)
      const exists = boards.data?.some((d) => d.name === tpl?.doc.name)
      if (tpl && !tpl.needs_target && !exists) {
        const made = await create.mutateAsync({ scope: 'user', doc: tpl.doc })
        await navigate({ to: '/', search: { board: made.id } })
      }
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
