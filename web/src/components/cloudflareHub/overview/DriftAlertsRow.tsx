import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import { NumberStepper } from '@/components/ui/number-stepper'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import {
  useRuntimeSettings,
  useSetRuntimeSetting,
} from '../../../queries/runtimeSettings'
import {
  COOLDOWN_MAX,
  DRIFT_ALERT_KEYS,
  DRIFT_KINDS,
  MIN_TOTAL_MAX,
} from './driftAlertModel'
import type { RuntimeSettingWrite } from '../../../types/runtimeSettings'

const asInt = (v: unknown, min: number) => {
  const n = Number(v)
  return Number.isInteger(n) && n >= min ? n : min
}
const asKinds = (v: unknown): string[] =>
  Array.isArray(v) ? v.filter((x): x is string => typeof x === 'string') : []

// Applies live through runtime settings; hidden when the server has none of them.
export function DriftAlertsRow() {
  const { t } = useTranslation('cloudflareHub')
  const { data } = useRuntimeSettings(Object.values(DRIFT_ALERT_KEYS))
  const save = useSetRuntimeSetting()
  const get = (k: string) => data?.settings?.find((s) => s.key === k)
  const enabled = get(DRIFT_ALERT_KEYS.enabled)
  if (!enabled) return null

  const write = (key: string, value: RuntimeSettingWrite) =>
    save.mutate(
      { key, value },
      { onError: (e) => toast.add({ type: 'error', title: e.message }) },
    )
  const on = enabled.value === true
  const kinds = asKinds(get(DRIFT_ALERT_KEYS.kinds)?.value)
  const toggleKind = (k: string) =>
    write(
      DRIFT_ALERT_KEYS.kinds,
      kinds.includes(k) ? kinds.filter((x) => x !== k) : [...kinds, k],
    )
  return (
    <div
      role="group"
      aria-label={t('driftAlerts.title')}
      className="flex flex-wrap items-center gap-x-3 gap-y-2 border-t border-border/50 pt-2"
    >
      <label className="flex items-center gap-2 text-xs font-medium">
        <Switch
          size="sm"
          checked={on}
          disabled={save.isPending}
          onCheckedChange={(v) => write(DRIFT_ALERT_KEYS.enabled, v)}
        />
        {t('driftAlerts.title')}
      </label>
      {on ? (
        <>
          <NumberStepper
            label={t('driftAlerts.minTotal')}
            value={asInt(get(DRIFT_ALERT_KEYS.minTotal)?.value, 1)}
            min={1}
            max={MIN_TOTAL_MAX}
            onChange={(n) => write(DRIFT_ALERT_KEYS.minTotal, String(n))}
          />
          <span className="text-xs text-muted-foreground">
            {t('driftAlerts.minTotal')}
          </span>
          <div
            role="group"
            aria-label={t('driftAlerts.critical')}
            className="flex items-center gap-1"
          >
            {DRIFT_KINDS.map((k) => (
              <Button
                key={k}
                type="button"
                size="sm"
                variant={kinds.includes(k) ? 'default' : 'ghost'}
                aria-pressed={kinds.includes(k)}
                disabled={save.isPending}
                onClick={() => toggleKind(k)}
              >
                {t(`driftAlerts.kind.${k}`)}
              </Button>
            ))}
          </div>
          <NumberStepper
            label={t('driftAlerts.cooldown')}
            value={asInt(get(DRIFT_ALERT_KEYS.cooldown)?.value, 1)}
            min={1}
            max={COOLDOWN_MAX}
            onChange={(n) => write(DRIFT_ALERT_KEYS.cooldown, String(n))}
          />
          <span className="text-xs text-muted-foreground">
            {t('driftAlerts.cooldown')}
          </span>
        </>
      ) : null}
      <Link
        to="/settings/event-webhooks"
        className="ml-auto text-xs text-muted-foreground underline-offset-2 hover:underline focus-visible:outline-2 focus-visible:outline-ring"
      >
        {t('driftAlerts.routes')}
      </Link>
    </div>
  )
}

// ref: 3aadbe4ab9ea
