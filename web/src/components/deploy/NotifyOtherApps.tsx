import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Checkbox } from '@/components/ui/checkbox'
import { appListQueryOptions } from '../../queries/apps'
import {
  createDeployNotifyTarget,
  fetchDeployNotifyTargets,
} from '../../queries/deployNotify'
import type { CreateDeployNotifyTargetRequest } from '../../types/deployNotify'

export interface ApplyFailure {
  app: string
  message: string
}

// One app at a time; an app that already has the channel is left alone.
export async function addNotifyTargetToApps(
  apps: string[],
  req: CreateDeployNotifyTargetRequest,
): Promise<ApplyFailure[]> {
  const failed: ApplyFailure[] = []
  for (const app of apps) {
    try {
      const existing = await fetchDeployNotifyTargets(app)
      if (existing.some((x) => x.channel_id === req.channel_id)) continue
      await createDeployNotifyTarget(app, req)
    } catch (err) {
      failed.push({
        app,
        message: err instanceof Error ? err.message : String(err),
      })
    }
  }
  return failed
}

export function NotifyOtherApps({
  appName,
  selected,
  onChange,
}: {
  appName: string
  selected: string[]
  onChange: (next: string[]) => void
}) {
  const { t } = useTranslation('alertUi')
  const apps = useQuery(appListQueryOptions())
  const names = (apps.data ?? [])
    .map((a) => a.name)
    .filter((name) => name !== appName)
  if (names.length === 0) return null
  const all = names.every((name) => selected.includes(name))

  return (
    <fieldset className="grid gap-2 text-sm">
      <legend className="mb-2 font-medium">{t('deployTarget.alsoAdd')}</legend>
      <label className="flex items-center gap-2">
        <Checkbox
          checked={all}
          indeterminate={!all && selected.length > 0}
          onCheckedChange={(on) => {
            onChange(on ? names : [])
          }}
        />
        {t('deployTarget.allApps', { total: names.length })}
      </label>
      <ul className="max-h-40 space-y-2 overflow-y-auto pl-6">
        {names.map((name) => (
          <li key={name}>
            <label className="flex items-center gap-2 break-all">
              <Checkbox
                checked={selected.includes(name)}
                onCheckedChange={(on) => {
                  onChange(
                    on
                      ? [...selected, name]
                      : selected.filter((x) => x !== name),
                  )
                }}
              />
              {name}
            </label>
          </li>
        ))}
      </ul>
    </fieldset>
  )
}

// ref: b8558b88b39b
