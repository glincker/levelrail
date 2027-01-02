import { LoadError } from '@/components/LoadError'
import { isHiddenError } from '@/lib/attentionIncomplete'
import { BriefText } from '@/components/ui/brief-text'
import { useTranslation } from 'react-i18next'
import {
  useIngressCloudflare,
  useSetIngressCloudflare,
} from '../queries/ingressCloudflare'
import { StatusPill } from './kit/StatusPill'
import { SettingRow } from './settingsKit/SettingRow'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { formatDateTime } from '@/lib/formatDate'
import { formatGoDuration } from '@/lib/goDuration'
import { formatRelativeTime } from '@/lib/relativeTime'

// Applies immediately (stored runtime setting), so it sits outside the
// card's Save form.
export function IngressCloudflareSwitch() {
  const { t, i18n } = useTranslation('ingressProtection')
  const { data, error, refetch } = useIngressCloudflare()
  const setPreset = useSetIngressCloudflare()
  if (error && !data && !isHiddenError(error)) {
    return (
      <section className="rounded-lg border border-border p-4">
        <LoadError
          title={t('cloudflare.label')}
          error={error}
          onRetry={() => void refetch()}
        />
      </section>
    )
  }
  if (!data) return null
  const on = data.preset === 'cloudflare'
  const interval = formatGoDuration(data.refresh_interval, i18n.language)
  const refreshed = data.last_refresh
    ? t('cloudflare.refreshedAgo', {
        when: formatRelativeTime(data.last_refresh),
      })
    : t('cloudflare.notRefreshed')

  return (
    <SettingRow
      id="cloudflare-client-ip"
      label={t('cloudflare.label')}
      htmlFor="cloudflare-client-ip-switch"
      hint={t('cloudflare.hint')}
      info={
        <div className="space-y-1.5">
          <BriefText text={t('cloudflare.helper')} />
          <p>
            {t('cloudflare.ranges', {
              count: data.ranges,
              source: t(`cloudflare.source.${data.ranges_source}`),
              interval,
            })}{' '}
            {data.last_refresh
              ? t('cloudflare.lastRefresh', {
                  when: formatDateTime(new Date(data.last_refresh)),
                })
              : t('cloudflare.neverRefreshed')}
          </p>
        </div>
      }
      status={
        <StatusPill
          size="sm"
          tone={data.last_error ? 'warning' : on ? 'success' : 'neutral'}
          title={
            data.last_error
              ? t('cloudflare.lastError', { error: data.last_error })
              : undefined
          }
          label={t('cloudflare.rangesChip', {
            count: data.ranges,
            refreshed,
          })}
        />
      }
      control={
        <Switch
          id="cloudflare-client-ip-switch"
          checked={on}
          disabled={setPreset.isPending}
          onCheckedChange={(next) => {
            setPreset.mutate(next ? 'cloudflare' : 'none', {
              onSuccess: () => {
                toast.add({
                  title: next
                    ? t('cloudflare.saved')
                    : t('cloudflare.savedOff'),
                  type: 'success',
                })
              },
              onError: (err) => {
                toast.add({
                  title: t('cloudflare.failed'),
                  description: err.message,
                  type: 'error',
                })
              },
            })
          }}
        />
      }
    >
      {data.last_error ? (
        <p role="status" className="text-xs text-tone-warning">
          {t('cloudflare.lastError', { error: data.last_error })}
        </p>
      ) : null}
    </SettingRow>
  )
}
