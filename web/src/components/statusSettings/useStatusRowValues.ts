import { useTranslation } from 'react-i18next'
import { ApiError } from '../../lib/apiError'
import { domainVerdict, VERDICT_TONE } from '../../lib/statusDomain'
import type { StatusSettingId } from '../../lib/statusPageSettingsIndex'
import {
  useStatusComponents,
  useStatusGroups,
  useStatusIncidents,
  useStatusSubscribers,
  useStatusWebhooks,
  type StatusPageSettings,
} from '../../queries/statusPage'
import { useStatusDomain } from '../../queries/statusPageDomain'
import {
  averageUptime,
  currentMonth,
  useUptimeReport,
} from '../../queries/statusUptime'
import type { SettingValueChip } from '../settingsKit/SettingIndexRow'

export type RowValues = Record<
  StatusSettingId,
  SettingValueChip | null | undefined
>

const neutral = (label: string): SettingValueChip => ({
  label,
  tone: 'neutral',
})

/** Chips come from the same queries the sheets use; undefined means loading. */
export function useStatusRowValues(saved: StatusPageSettings) {
  const { t } = useTranslation('statusPage')
  const components = useStatusComponents()
  const groups = useStatusGroups()
  const incidents = useStatusIncidents()
  const webhooks = useStatusWebhooks()
  const subscribers = useStatusSubscribers()
  const uptime = useUptimeReport(currentMonth())
  const domain = useStatusDomain(saved.custom_domain !== '')

  function count<T>(
    q: { data?: T[]; isError: boolean },
    label: (n: number) => string,
  ) {
    if (q.isError) return null
    return q.data ? neutral(label(q.data.length)) : undefined
  }

  const open = incidents.data?.filter(
    (i) => i.status !== 'resolved' && i.status !== 'completed',
  )
  const verdict = domain.data ? domainVerdict(domain.data) : null
  const average = averageUptime(uptime.data?.rows)
  const branded = Boolean(saved.accent || saved.logo_url || saved.about)

  let domainChip: SettingValueChip | null | undefined = domain.isError
    ? null
    : undefined
  if (!saved.custom_domain) domainChip = neutral(t('verdict.unset'))
  else if (verdict) {
    domainChip = {
      label: t(`verdict.${verdict}`),
      tone: VERDICT_TONE[verdict],
    }
  }

  let subscriberChip: SettingValueChip | null | undefined
  if (subscribers.error) {
    subscriberChip =
      subscribers.error instanceof ApiError && subscribers.error.status === 403
        ? { label: t('value.noAccess'), tone: 'warning' }
        : null
  } else if (subscribers.data) {
    subscriberChip = neutral(
      t('value.subscribers', { n: subscribers.data.confirmed }),
    )
  }

  const values: RowValues = {
    'sp.publish': saved.enabled
      ? { label: t('value.published'), tone: 'success' }
      : neutral(t('value.off')),
    'sp.branding': neutral(t(branded ? 'value.custom' : 'value.default')),
    'sp.domain': domainChip,
    'sp.components': count(components, (n) =>
      t('value.components', { n, groups: groups.data?.length ?? 0 }),
    ),
    'sp.incidents': open
      ? {
          label: t('value.open', { n: open.length }),
          tone: open.length > 0 ? 'warning' : 'neutral',
        }
      : incidents.isError
        ? null
        : undefined,
    'sp.subscribers': subscriberChip,
    'sp.webhooks': count(webhooks, (n) => t('value.webhooks', { n })),
    'sp.links': neutral(
      t(saved.enabled ? 'value.ready' : 'value.afterPublish'),
    ),
    'sp.uptime': uptime.data
      ? neutral(
          average === null ? t('settings.noData') : `${average.toFixed(2)}%`,
        )
      : uptime.isError
        ? null
        : undefined,
  }
  return {
    values,
    componentCount: components.data?.length ?? 0,
    verdict,
    domainUrl: domain.data?.url,
    polling: verdict === 'propagating' || verdict === 'certPending',
  }
}

// ref: 57a0997a9313
