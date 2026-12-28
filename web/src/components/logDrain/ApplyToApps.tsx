import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { appKeys, setLogDrain, useAppListOptional } from '../../queries/apps'
import type { LogDrainInput } from '../../types/appDetail'

/** Applies the drain just saved to other apps, one request each. */
export function ApplyToApps({
  appName,
  drain,
  onClose,
}: {
  appName: string
  // Holds the typed secrets, so it stays in component state and never in the query cache.
  drain: Partial<LogDrainInput>
  onClose: () => void
}) {
  const { t } = useTranslation('integrations')
  const queryClient = useQueryClient()
  const apps = useAppListOptional()
  const [picked, setPicked] = useState<string[]>([])
  const [running, setRunning] = useState(false)
  const [result, setResult] = useState('')
  const others = (Array.isArray(apps.data) ? apps.data : [])
    .map((a) => a.name)
    .filter((n) => n !== appName)
  if (others.length === 0) return null

  const apply = async () => {
    setRunning(true)
    const failed: string[] = []
    for (const name of picked) {
      try {
        await setLogDrain(name, drain)
        void queryClient.invalidateQueries({ queryKey: appKeys.detail(name) })
      } catch {
        failed.push(name)
      }
    }
    setResult(
      failed.length > 0
        ? t('logDrain.applyFailed', { apps: failed.join(', ') })
        : t('logDrain.applied', { count: picked.length }),
    )
    setPicked(failed)
    setRunning(false)
  }

  return (
    <fieldset className="space-y-2 rounded-lg border border-input p-3 text-sm">
      <legend className="px-1 font-medium">{t('logDrain.useOnOthers')}</legend>
      <p className="text-muted-foreground">{t('logDrain.applyHint')}</p>
      <div className="max-h-40 space-y-1 overflow-auto">
        {others.map((name) => (
          <label key={name} className="flex items-center gap-2 break-all">
            <input
              type="checkbox"
              checked={picked.includes(name)}
              disabled={running}
              onChange={(e) => {
                setPicked((prev) =>
                  e.target.checked
                    ? [...prev, name]
                    : prev.filter((n) => n !== name),
                )
              }}
            />
            {name}
          </label>
        ))}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          size="sm"
          variant="ghost"
          disabled={running}
          onClick={() => {
            setPicked(others)
          }}
        >
          {t('logDrain.selectAll')}
        </Button>
        <Button
          type="button"
          size="sm"
          disabled={running || picked.length === 0}
          onClick={() => {
            void apply()
          }}
        >
          {t(running ? 'logDrain.applying' : 'logDrain.apply', {
            count: picked.length,
          })}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={running}
          onClick={onClose}
        >
          {t('logDrain.applyClose')}
        </Button>
      </div>
      <p role="status" className="text-foreground">
        {result}
      </p>
    </fieldset>
  )
}

// ref: 1d83d767be9e
