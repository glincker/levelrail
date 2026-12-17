import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import type { IngressSettings } from '../queries/domains'
import { StatusPill } from './kit/StatusPill'
import { SettingRow } from './settingsKit/SettingRow'
import { FieldError } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'

export function IngressUpstreamFields({
  settings,
  upstream,
  onUpstreamChange,
  port,
  onPortChange,
  invalid,
}: {
  settings: IngressSettings
  upstream: boolean
  onUpstreamChange: (next: boolean) => void
  port: string
  onPortChange: (next: string) => void
  invalid?: boolean
}) {
  const { t } = useTranslation('domains')

  return (
    <>
      <SettingRow
        label={t('ingressUpstream.switchLabel')}
        htmlFor="tls-terminated-upstream"
        hint={
          upstream && settings.acme_enabled
            ? t('ingressUpstream.acmeSkipped')
            : t('ingressUpstream.switchHint')
        }
        info={
          <div className="space-y-1.5">
            <p>{t('ingressUpstream.switchHelp')}</p>
            {settings.tls_terminated_upstream ? (
              <p>{t('ingressUpstream.bannerBody')}</p>
            ) : null}
          </div>
        }
        status={
          settings.tls_terminated_upstream ? (
            <StatusPill
              size="sm"
              tone="success"
              icon={<ShieldCheckGlassIcon size="1em" aria-hidden="true" />}
              label={t('ingressUpstream.bannerTitle')}
            />
          ) : null
        }
        control={
          <Switch
            id="tls-terminated-upstream"
            checked={upstream}
            onCheckedChange={onUpstreamChange}
          />
        }
      >
        {settings.tls_terminated_upstream &&
        settings.trusted_proxies_missing ? (
          <p className="flex items-start gap-1.5 text-xs text-tone-warning">
            <TriangleAlertGlassIcon
              size="1.1em"
              aria-hidden="true"
              className="mt-px shrink-0"
            />
            {t('ingressUpstream.trustedProxiesMissing')}
          </p>
        ) : null}
      </SettingRow>
      <SettingRow
        label={t('ingressUpstream.portLabel')}
        htmlFor="public-https-port"
        hint={t('ingressUpstream.portHint')}
        info={t('ingressUpstream.portHelp')}
        control={
          <Input
            id="public-https-port"
            inputMode="numeric"
            className="w-24 text-right font-mono"
            placeholder="443"
            aria-invalid={invalid || undefined}
            value={port}
            onChange={(e) => {
              onPortChange(e.target.value)
            }}
          />
        }
      >
        {invalid ? (
          <FieldError
            errors={[{ message: t('ingressUpstream.portInvalid') }]}
          />
        ) : null}
      </SettingRow>
    </>
  )
}
