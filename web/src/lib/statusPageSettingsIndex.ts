// One index for the status page settings: rows, in-page search and palette.
export const STATUS_SETTING_GROUPS = [
  'page',
  'domain',
  'content',
  'audience',
] as const

export type StatusSettingGroup = (typeof STATUS_SETTING_GROUPS)[number]

export const STATUS_SETTINGS = [
  {
    id: 'sp.publish',
    key: 'publish',
    group: 'page',
    keywords: 'publish enable title description unpublish',
  },
  {
    id: 'sp.branding',
    key: 'branding',
    group: 'page',
    keywords: 'branding logo accent colour color about website noindex footer',
  },
  {
    id: 'sp.domain',
    key: 'domain',
    group: 'domain',
    keywords:
      'domain subdomain dns wildcard ssl tls certificate https record cname',
  },
  {
    id: 'sp.components',
    key: 'components',
    group: 'content',
    keywords: 'components groups apps checks services uptime extra pages slug',
  },
  {
    id: 'sp.incidents',
    key: 'incidents',
    group: 'content',
    keywords: 'incident maintenance announcement outage declare',
  },
  {
    id: 'sp.subscribers',
    key: 'subscribers',
    group: 'audience',
    keywords: 'subscribers email mailing list export',
  },
  {
    id: 'sp.webhooks',
    key: 'webhooks',
    group: 'audience',
    keywords: 'webhooks signed events notify',
  },
  {
    id: 'sp.links',
    key: 'links',
    group: 'audience',
    keywords: 'links badge atom rss feed markdown embed',
  },
  {
    id: 'sp.uptime',
    key: 'uptime',
    group: 'audience',
    keywords: 'uptime report month availability sla',
  },
] as const satisfies readonly {
  id: string
  key: string
  group: StatusSettingGroup
  keywords: string
}[]

export type StatusSettingId = (typeof STATUS_SETTINGS)[number]['id']

export function isStatusSettingId(id: string): id is StatusSettingId {
  return STATUS_SETTINGS.some((e) => e.id === id)
}

// ref: 853eec10d134
