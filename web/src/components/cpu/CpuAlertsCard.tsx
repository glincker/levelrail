import { useState, type SyntheticEvent } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useAppListOptional } from '../../queries/apps'
import { useCreateAlertRule } from '../../queries/alerts'
import {
  useDefaultAlerts,
  useSetDefaultAlertEnabled,
} from '../../queries/alertDefaults'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import { useRootAnswer } from '../../hooks/useIsRoot'
import {
  CPU_ALERT_SETTINGS,
  CPU_ALERT_SETTING_KEYS,
  isCpuAlertId,
  settingNumber,
} from '../../lib/cpuAlerts'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { Skeleton } from '@/components/ui/skeleton'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'

function BuiltInCpuAlerts() {
  const { t } = useTranslation('nodes')
  const defaults = useDefaultAlerts()
  const settings = useRuntimeSettings(CPU_ALERT_SETTING_KEYS)
  const set = useSetDefaultAlertEnabled()
  const { root } = useRootAnswer()

  if (defaults.isPending) return <Skeleton className="h-24 w-full" />
  if (defaults.isError) {
    return (
      <p role="alert" className="text-sm text-destructive">
        {t('cpu.alertsError')}
      </p>
    )
  }
  const list = defaults.data.filter((a) => a.kind === 'cpu_pressure')
  if (list.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">{t('cpu.alertsNone')}</p>
    )
  }
  return (
    <>
      {root === false ? (
        <p className="text-xs text-muted-foreground">
          {t('cpu.alertsRootOnly')}
        </p>
      ) : null}
      <ul className="divide-y divide-border">
        {list.map((a) => {
          const keys = isCpuAlertId(a.id) ? CPU_ALERT_SETTINGS[a.id] : undefined
          const percent = keys
            ? settingNumber(settings.data?.settings, keys.percent)
            : undefined
          const minutes = keys
            ? settingNumber(settings.data?.settings, keys.minutes)
            : undefined
          return (
            <li
              key={a.id}
              className="flex items-center justify-between gap-3 py-2"
            >
              <div className="min-w-0">
                <p className="text-sm">
                  {a.name}{' '}
                  {a.firing ? (
                    <Badge variant="destructive">{t('cpu.firing')}</Badge>
                  ) : null}
                </p>
                <p className="text-xs text-muted-foreground">
                  {percent !== undefined && minutes !== undefined
                    ? t('cpu.threshold', { percent, minutes })
                    : t('cpu.thresholdUnknown')}
                </p>
              </div>
              <Switch
                aria-label={t('cpu.toggle', { name: a.name })}
                checked={a.enabled}
                disabled={root !== true || set.isPending}
                onCheckedChange={(enabled) =>
                  set.mutate(
                    { id: a.id, enabled },
                    {
                      onError: () =>
                        toast.add({
                          title: t('cpu.toggleError'),
                          type: 'error',
                        }),
                    },
                  )
                }
              />
            </li>
          )
        })}
      </ul>
    </>
  )
}

function ContainerCpuRuleForm() {
  const { t } = useTranslation('nodes')
  const apps = useAppListOptional()
  const settings = useRuntimeSettings(CPU_ALERT_SETTING_KEYS)
  const [picked, setPicked] = useState('')
  const [percent, setPercent] = useState<string>()
  const [minutes, setMinutes] = useState<string>()
  const names = (apps.data ?? []).map((a) => a.name)
  const app = picked || (names[0] ?? '')
  const keys = CPU_ALERT_SETTINGS['cpu-container']
  const pct =
    percent ??
    String(settingNumber(settings.data?.settings, keys.percent) ?? '')
  const mins =
    minutes ??
    String(settingNumber(settings.data?.settings, keys.minutes) ?? '')
  const create = useCreateAlertRule(app)
  const valid = app !== '' && Number(pct) > 0 && Number(mins) > 0

  function submit(e: SyntheticEvent) {
    e.preventDefault()
    if (!valid) return
    create.mutate(
      {
        name: t('cpu.ruleName', { app }),
        kind: 'cpu_pressure',
        metric: 'container',
        threshold: Number(pct),
        for_duration: `${Number(mins)}m`,
        enabled: true,
      },
      {
        onSuccess: () =>
          toast.add({ title: t('cpu.ruleCreated', { app }), type: 'success' }),
      },
    )
  }

  if (names.length === 0) return null
  return (
    <form onSubmit={submit} className="space-y-2">
      <h3 className="text-sm font-medium">{t('cpu.formTitle')}</h3>
      <div className="flex flex-wrap items-end gap-2">
        <label className="grid gap-1 text-xs text-muted-foreground">
          {t('cpu.formApp')}
          <NativeSelect value={app} onChange={(e) => setPicked(e.target.value)}>
            {names.map((n) => (
              <option key={n} value={n}>
                {n}
              </option>
            ))}
          </NativeSelect>
        </label>
        <label className="grid w-32 gap-1 text-xs text-muted-foreground">
          {t('cpu.formPercent')}
          <Input
            type="number"
            min={1}
            value={pct}
            onChange={(e) => setPercent(e.target.value)}
          />
        </label>
        <label className="grid w-28 gap-1 text-xs text-muted-foreground">
          {t('cpu.formMinutes')}
          <Input
            type="number"
            min={1}
            value={mins}
            onChange={(e) => setMinutes(e.target.value)}
          />
        </label>
        <Button type="submit" size="sm" disabled={!valid || create.isPending}>
          {create.isPending ? t('cpu.creating') : t('cpu.create')}
        </Button>
      </div>
      <p className="text-xs text-muted-foreground">
        {valid
          ? t('cpu.formEffect', { app, percent: pct, minutes: mins })
          : t('cpu.formIncomplete')}
      </p>
      {create.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {create.error.message}
        </p>
      ) : null}
    </form>
  )
}

export function CpuAlertsCard() {
  const { t } = useTranslation('nodes')
  return (
    <Card>
      <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-2">
        <CardTitle>{t('cpu.alertsTitle')}</CardTitle>
        <Link to="/alerts" className="text-xs underline underline-offset-2">
          {t('cpu.allAlerts')}
        </Link>
      </CardHeader>
      <CardContent className="space-y-4">
        <p className="text-xs text-muted-foreground">{t('cpu.alertsHint')}</p>
        <BuiltInCpuAlerts />
        <ContainerCpuRuleForm />
      </CardContent>
    </Card>
  )
}

// ref: 123483fbb05e
