// Demo status page, so the management screen and its delete confirms have rows.
import type {
  StatusComponent,
  StatusIncident,
  StatusPageSettings,
  StatusSubscribers,
  StatusWebhook,
} from '../../queries/statusPage'

const SETTINGS: StatusPageSettings = {
  enabled: true,
  title: 'Example status',
  description: 'Current status of our public services',
  custom_domain: '',
  public_path: '/status',
}

const COMPONENTS: StatusComponent[] = [
  {
    id: 'sc-1',
    kind: 'app',
    target: 'storefront-web',
    display_name: 'Storefront',
    position: 0,
  },
  {
    id: 'sc-2',
    kind: 'app',
    target: 'platform-api',
    display_name: 'API',
    position: 1,
  },
]

const INCIDENTS: StatusIncident[] = [
  {
    id: 'si-1',
    kind: 'incident',
    title: 'Slow checkout responses',
    status: 'monitoring',
    impact: 'minor',
    component_ids: ['sc-1'],
  },
]

const PREVIEW = {
  title: SETTINGS.title,
  status: 'operational',
  status_text: 'All systems operational',
  components: COMPONENTS.map((c) => ({
    name: c.display_name,
    status: 'operational',
    uptime_90d: null,
  })),
}

const SUBSCRIBERS: StatusSubscribers = {
  enabled: true,
  mail_ready: true,
  confirmed: 1,
  pending: 1,
  subscribers: [
    {
      id: 'ss-1',
      email: 'ops@example.com',
      status: 'confirmed',
      created_at: '2026-01-04T09:00:00Z',
      confirmed_at: '2026-01-04T09:05:00Z',
    },
    {
      id: 'ss-2',
      email: 'team@example.com',
      status: 'pending',
      created_at: '2026-01-06T12:00:00Z',
    },
  ],
}

const WEBHOOKS: StatusWebhook[] = []

export function statusPageRead(path: string): unknown {
  switch (path) {
    case '/api/v1/status-page':
      return SETTINGS
    case '/api/v1/status-page/components':
      return COMPONENTS
    case '/api/v1/status-page/incidents':
      return INCIDENTS
    case '/api/v1/status-page/preview':
      return PREVIEW
    case '/api/v1/status-page/subscribers':
      return SUBSCRIBERS
    case '/api/v1/status-page/webhooks':
      return WEBHOOKS
    case '/api/v1/status-page/groups':
    case '/api/v1/status-page/templates':
      return []
    default:
      return undefined
  }
}
