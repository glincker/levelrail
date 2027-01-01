import { useWatch, type Control, type UseFormSetValue } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { useDiscoverAppHealth } from '../queries/healthDiscovery'
import { useHealthPresets } from '../queries/healthPresets'
import { presetTiming } from '../lib/healthCheckDefaults'
import {
  toProbeFieldValues,
  type ProbeFormValues,
} from '../lib/healthProbeForm'
import { Button } from '@/components/ui/button'
import { SelectableCard } from '@/components/ui/selectable-card'
import type { HealthFormValues } from './ProbeFields'

type Setup = 'web' | 'port' | 'off' | 'custom'

function currentSetup(v: HealthFormValues): Setup {
  if (!v.readiness.enabled && !v.liveness.enabled && !v.startup.enabled)
    return 'off'
  if (!v.readiness.enabled || !v.liveness.enabled) return 'custom'
  if (v.readiness.useTcp && v.liveness.useTcp) return 'port'
  const isWeb = (p: ProbeFormValues) => !p.useTcp && !p.useExec
  return isWeb(v.readiness) && isWeb(v.liveness) ? 'web' : 'custom'
}

/** Fills readiness and liveness in one click. Nothing is saved until the form is. */
export function HealthQuickSetup({
  appName,
  control,
  setValue,
}: {
  appName: string
  control: Control<HealthFormValues>
  setValue: UseFormSetValue<HealthFormValues>
}) {
  const { t } = useTranslation('appRows')
  const catalog = useHealthPresets()
  const discover = useDiscoverAppHealth()
  const [readiness, liveness, startup] = useWatch({
    control,
    name: ['readiness', 'liveness', 'startup'],
  })
  const setup = currentSetup({ readiness, liveness, startup })

  function fill(check: { path: string } | { useTcp: true }) {
    for (const kind of ['readiness', 'liveness'] as const) {
      setValue(
        kind,
        {
          ...toProbeFieldValues(null),
          enabled: true,
          ...check,
          ...presetTiming(catalog?.[kind], kind),
        },
        { shouldDirty: true, shouldValidate: true },
      )
    }
  }

  function detect() {
    discover.mutate(appName, {
      onSuccess: (result) => {
        if (result.found) fill({ path: result.found })
      },
    })
  }

  function turnOff() {
    discover.reset()
    for (const kind of ['readiness', 'liveness', 'startup'] as const) {
      setValue(`${kind}.enabled`, false, { shouldDirty: true })
    }
  }

  const checkLabel = (p: ProbeFormValues) => {
    if (p.useTcp) return t('healthQuick.check.port')
    const what = p.useExec ? p.execCommand.trim() : p.path.trim()
    return what || t('healthQuick.check.missing')
  }

  const options = [
    { id: 'web', onSelect: detect },
    {
      id: 'port',
      onSelect: () => {
        discover.reset()
        fill({ useTcp: true })
      },
    },
    { id: 'off', onSelect: turnOff },
  ] as const
  const answered = discover.data?.found
    ? []
    : (discover.data?.attempts ?? []).filter((a) => a.success)

  return (
    <div className="space-y-2">
      <div
        role="group"
        aria-label={t('healthQuick.label')}
        className="grid gap-2 sm:grid-cols-3"
      >
        {options.map((o) => (
          <SelectableCard
            key={o.id}
            selected={setup === o.id}
            onSelect={o.onSelect}
            disabled={discover.isPending}
            className="min-w-0 space-y-0.5 p-3 pr-8"
          >
            <span className="block text-sm font-medium">
              {t(`healthQuick.${o.id}.title`)}
            </span>
            <span className="block text-xs text-muted-foreground">
              {t(`healthQuick.${o.id}.hint`)}
            </span>
          </SelectableCard>
        ))}
      </div>
      <div className="space-y-2 text-sm" aria-live="polite">
        {discover.isPending ? (
          <p className="text-muted-foreground">{t('healthQuick.detecting')}</p>
        ) : discover.isError ? (
          <p className="text-destructive">
            {t('healthQuick.failed', { message: discover.error.message })}
          </p>
        ) : answered.length > 0 ? (
          <div
            role="group"
            aria-label={t('healthQuick.several')}
            className="flex flex-wrap items-center gap-1.5"
          >
            <span className="text-muted-foreground">
              {t('healthQuick.several')}
            </span>
            {answered.map((a) => (
              <Button
                key={a.path}
                type="button"
                size="xs"
                aria-pressed={readiness.path === a.path}
                variant={readiness.path === a.path ? 'secondary' : 'outline'}
                className="font-mono"
                onClick={() => {
                  fill({ path: a.path })
                }}
              >
                {a.path}
              </Button>
            ))}
          </div>
        ) : discover.data && !discover.data.found ? (
          <p className="text-muted-foreground">{t('healthQuick.nothing')}</p>
        ) : null}
        <p className="text-muted-foreground">
          {readiness.enabled
            ? t('healthQuick.summary.readyOn', { check: checkLabel(readiness) })
            : t('healthQuick.summary.readyOff')}{' '}
          {liveness.enabled
            ? t('healthQuick.summary.liveOn', { check: checkLabel(liveness) })
            : t('healthQuick.summary.liveOff')}
        </p>
      </div>
    </div>
  )
}
