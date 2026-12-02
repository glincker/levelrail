import { useState, type ComponentType } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import {
  BoxesGlassIcon,
  ContainerGlassIcon,
  FileCodeGlassIcon,
  HouseGlassIcon,
  ServerGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { useIsRoot } from '@/hooks/useIsRoot'
import { setLocalMode } from '@/hooks/useUiMode'
import { writeNavRaw } from '@/components/shell/useNavPrefs'
import { NAV_PREFS_STORAGE_KEY } from '@/lib/navConfig'
import { EMPTY_NAV_PREFS } from '@/lib/navPrefs'
import {
  UI_MODES,
  UI_MODE_DISMISSED_STORAGE_KEY,
  UI_MODE_KEY,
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

type Icon = ComponentType<{ className?: string; 'aria-hidden'?: boolean }>

const ICONS: Record<UiMode, Icon> = {
  laptop: TerminalGlassIcon,
  homelab: HouseGlassIcon,
  'vps-single': ServerGlassIcon,
  'vps-multi': BoxesGlassIcon,
  'team-k8s': ContainerGlassIcon,
  iac: FileCodeGlassIcon,
}

/** ModePicker shows six tiles, then a short diff of what the chosen mode changes before applying it. */
export function ModePicker({
  current,
  onDone,
}: {
  current: UiMode | null
  onDone: () => void
}) {
  const { t } = useTranslation('dashboard')
  const { t: tSteps } = useTranslation('getStarted')
  const isRoot = useIsRoot()
  const navigate = useNavigate()
  const settings = useRuntimeSettings()
  const templates = useDashboardTemplates()
  const boards = useDashboards()
  const setSetting = useSetRuntimeSetting()
  const create = useCreateDashboard()
  const queryClient = useQueryClient()
  const [picked, setPicked] = useState<UiMode | null>(null)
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

  if (picked) {
    const diff = modeDiff(picked, storedNavRaw(), sources)
    const keys = Object.keys(diff.settings)
    return (
      <div className="space-y-2">
        <p className="text-sm font-medium text-foreground">
          {t(`mode.modes.${picked}.name`)}
        </p>
        <ul className="space-y-0.5 text-xs text-muted-foreground">
          <li>{t('mode.diff.pack', { pack: diff.pack })}</li>
          <li>
            {diff.hiddenGroups && diff.hiddenGroups.length > 0
              ? t('mode.diff.hide', { groups: diff.hiddenGroups.join(', ') })
              : t('mode.diff.navKept')}
          </li>
          <li>
            {t('mode.diff.checklist', {
              steps: diff.checklist
                .map((s) => tSteps(`steps.${s}.title`))
                .join(', '),
            })}
          </li>
          {keys.length > 0 ? (
            <li>{t('mode.diff.settings', { keys: keys.join(', ') })}</li>
          ) : null}
        </ul>
        <p className="text-xs text-muted-foreground">{t('mode.diff.safe')}</p>
        <div className="flex flex-wrap gap-2">
          {isRoot ? (
            <Button
              size="sm"
              disabled={busy}
              onClick={() => {
                void apply(picked, true)
              }}
            >
              {t('mode.applyAll')}
            </Button>
          ) : null}
          <Button
            size="sm"
            variant={isRoot ? 'outline' : 'default'}
            disabled={busy}
            onClick={() => {
              void apply(picked, false)
            }}
          >
            {t('mode.applyMe')}
          </Button>
          <Button
            size="sm"
            variant="ghost"
            disabled={busy}
            onClick={() => {
              setPicked(null)
            }}
          >
            {t('mode.back')}
          </Button>
        </div>
      </div>
    )
  }

  return (
    <ul className="grid grid-cols-1 gap-2 sm:grid-cols-2 xl:grid-cols-3">
      {UI_MODES.map((m) => {
        const Icon = ICONS[m]
        return (
          <li key={m}>
            <button
              type="button"
              onClick={() => {
                setPicked(m)
              }}
              aria-pressed={m === current}
              className={cn(
                'flex w-full items-center gap-2 rounded-lg border border-border bg-card px-3 py-2 text-left hover:bg-muted pointer-coarse:min-h-10',
                m === current && 'border-primary bg-muted',
              )}
            >
              <Icon
                aria-hidden
                className="size-5 shrink-0 text-muted-foreground"
              />
              <span className="min-w-0">
                <span className="block text-sm font-medium text-foreground">
                  {t(`mode.modes.${m}.name`)}
                </span>
                <span className="block truncate text-xs text-muted-foreground">
                  {t(`mode.modes.${m}.hint`)}
                </span>
              </span>
            </button>
          </li>
        )
      })}
    </ul>
  )
}
