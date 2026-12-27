import { screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { AlertDefaultsPanel } from './AlertDefaultsPanel'
import { CertExpiryInboxCard } from './CertExpiryInboxCard'
import { CpuAlertsCard } from './cpu/CpuAlertsCard'
import { NodeDiskAlertBar } from './nodes/NodeDiskAlertBar'

let root: boolean | undefined

vi.mock('../hooks/useIsRoot', () => ({ useRootAnswer: () => ({ root }) }))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => true }),
}))
vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  Link: ({ children }: { children?: React.ReactNode }) => (
    <a href="/">{children}</a>
  ),
}))
vi.mock('../queries/alertDefaults', () => {
  const alert = (id: string, kind: string, enabled: boolean) => ({
    id,
    name: id,
    kind,
    enabled,
    severity: 'warning',
    firing: false,
  })
  const idle = () => ({ mutate: vi.fn(), isPending: false })
  return {
    DIGEST_ON_SCHEDULE: 'weekly',
    useDefaultAlerts: () => ({
      isPending: false,
      isError: false,
      data: [
        alert('cpu', 'cpu_pressure', true),
        alert('disk', 'node_disk_space', false),
      ],
    }),
    useDefaultAlertSettings: () => ({
      data: { enabled: true, digest_schedule: 'off' },
    }),
    useDigestPreview: () => ({
      isPending: false,
      isError: false,
      data: undefined,
    }),
    useSetDefaultAlertEnabled: idle,
    useResetDefaultAlerts: idle,
    useUpdateDefaultAlertSettings: idle,
  }
})
vi.mock('../queries/certExpiryEmail', () => ({
  useCertExpiryEmail: () => ({ data: { enabled: false, available: true } }),
  useSetCertExpiryEmail: () => ({ mutate: vi.fn(), isPending: false }),
}))

const REASON = 'Only a root account can change these alerts.'
const notice = {
  domain: 'app.example.com',
  daysLeft: 2,
  issuer: 'R3',
  reason: 'Renewal is overdue',
  dns: true,
}

const off = (el: HTMLElement) =>
  el.getAttribute('aria-disabled') === 'true' ||
  el.hasAttribute('disabled') ||
  el.hasAttribute('data-disabled')

const views = [
  ['default alerts', () => <AlertDefaultsPanel />],
  ['certificate card', () => <CertExpiryInboxCard notice={notice} />],
  ['CPU alerts', () => <CpuAlertsCard />],
] as const

describe('alert settings for the whole server', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', () => Promise.resolve(Response.json([])))
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it.each(views)('locks the %s and says why without root', (_name, View) => {
    root = false
    renderWithQueryI18n(<View />)
    expect(screen.getAllByRole('switch').every(off)).toBe(true)
    expect(screen.getByText(REASON)).toBeTruthy()
  })

  it.each(views)('leaves the %s open for root', (_name, View) => {
    root = true
    renderWithQueryI18n(<View />)
    expect(screen.getAllByRole('switch').some(off)).toBe(false)
    expect(screen.queryByText(REASON)).toBeNull()
  })

  it('locks the disk alert button without root', () => {
    root = false
    renderWithQueryI18n(<NodeDiskAlertBar />)
    expect(off(screen.getByRole('button'))).toBe(true)
    expect(screen.getByText(REASON)).toBeTruthy()
  })
})
