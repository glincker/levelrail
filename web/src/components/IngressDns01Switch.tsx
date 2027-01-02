import { LoadError } from '@/components/LoadError'
import { isHiddenError } from '@/lib/attentionIncomplete'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { useIngressDns01, useSetIngressDns01 } from '../queries/ingressDns01'
import { PLATFORM_ANCHORS } from '../lib/platformSettingsIndex'
import { StatusPill } from './kit/StatusPill'
import { SettingRow } from './settingsKit/SettingRow'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'

// Applies immediately (stored runtime setting), so it sits outside the
// card's Save form.
export function IngressDns01Switch() {
  const { t } = useTranslation('dns01')
  const { data, error, refetch } = useIngressDns01()
  const setDns01 = useSetIngressDns01()
  if (error && !data && !isHiddenError(error)) {
    return (
      <section className="rounded-lg border border-border p-4">
        <LoadError
          title={t('label')}
          error={error}
          onRetry={() => void refetch()}
        />
      </section>
    )
  }
  if (!data) return null

  // An already-on switch stays usable so it can always be turned off.
  const blocked = !data.provider_connected && !data.enabled

  return (
    <SettingRow
      id={PLATFORM_ANCHORS.dns01}
      label={t('label')}
      htmlFor="dns01-all-hosts-switch"
      hint={t('helper')}
      disabled={blocked}
      fix={
        blocked ? (
          <>
            <span className="text-muted-foreground">{t('noProvider')}</span>
            <Link
              to="/settings/platform/dns-providers"
              className="font-medium text-primary underline-offset-4 hover:underline"
            >
              {t('connectProvider')}
            </Link>
          </>
        ) : null
      }
      status={
        <StatusPill
          size="sm"
          tone={data.provider_connected ? 'success' : 'warning'}
          label={
            data.provider_connected
              ? t('providerConnected')
              : t('providerMissing')
          }
        />
      }
      control={
        <Switch
          id="dns01-all-hosts-switch"
          checked={data.enabled}
          disabled={blocked || setDns01.isPending}
          onCheckedChange={(next) => {
            setDns01.mutate(next, {
              onSuccess: (updated) => {
                toast.add({
                  title: updated.enabled ? t('saved') : t('savedOff'),
                  type: 'success',
                })
              },
              onError: (err) => {
                toast.add({
                  title: next ? t('enableFailed') : t('disableFailed'),
                  description: err.message,
                  type: 'error',
                })
              },
            })
          }}
        />
      }
    />
  )
}
