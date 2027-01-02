import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import {
  appIngressLimitsQueryOptions,
  useAppUpstreamSave,
  type AppIngressLimits,
  type AppUpstreamUpdate,
} from '../queries/ingressEdge'
import { LoadError } from './LoadError'

function UpstreamForm({
  appName,
  limits,
}: {
  appName: string
  limits: AppIngressLimits
}) {
  const { t } = useTranslation('https')
  const save = useAppUpstreamSave(appName)
  const [raw, setRaw] = useState(
    limits.max_in_flight ? String(limits.max_in_flight) : '',
  )
  const n = Number(raw.trim())
  const valid = Number.isInteger(n) && n >= 0

  function submit(update: AppUpstreamUpdate) {
    save.mutate(update, {
      onSuccess: () => {
        toast.add({ title: t('upstream.saved'), type: 'success' })
      },
      onError: (e) => {
        toast.add({ title: e.message, type: 'error' })
      },
    })
  }

  return (
    <div className="space-y-4">
      <Field>
        <div className="flex items-center gap-3">
          <Switch
            id="app-h2c"
            checked={limits.upstream_protocol === 'h2c'}
            disabled={save.isPending}
            onCheckedChange={(on) => {
              submit({ upstream_protocol: on ? 'h2c' : 'http' })
            }}
          />
          <FieldLabel htmlFor="app-h2c">{t('upstream.h2c')}</FieldLabel>
        </div>
        <FieldDescription>{t('upstream.h2cHelp')}</FieldDescription>
      </Field>
      <Field>
        <FieldLabel htmlFor="app-max-in-flight">
          {t('upstream.maxInFlight')}
        </FieldLabel>
        <div className="flex items-center gap-2">
          <Input
            id="app-max-in-flight"
            inputMode="numeric"
            className="w-28 font-mono"
            placeholder={t('upstream.noCap')}
            aria-invalid={!valid}
            value={raw}
            onChange={(e) => {
              setRaw(e.target.value)
            }}
          />
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={!valid || save.isPending || n === limits.max_in_flight}
            onClick={() => {
              submit({ max_in_flight: n })
            }}
          >
            {t('upstream.save')}
          </Button>
        </div>
        <FieldDescription>
          {valid ? t('upstream.maxHelp') : t('upstream.invalid')}
        </FieldDescription>
      </Field>
    </div>
  )
}

export function AppUpstreamControl({ appName }: { appName: string }) {
  const { t } = useTranslation('https')
  const { data, error, refetch } = useQuery(
    appIngressLimitsQueryOptions(appName),
  )
  if (error && !data) {
    return (
      <LoadError
        title={t('upstream.title')}
        error={error}
        onRetry={() => void refetch()}
      />
    )
  }
  if (!data) return null
  return (
    <div className="space-y-3 border-t border-border pt-4">
      <h3 className="text-sm font-medium">{t('upstream.title')}</h3>
      <UpstreamForm key={data.max_in_flight} appName={appName} limits={data} />
    </div>
  )
}

// ref: 325741cf4fe6
