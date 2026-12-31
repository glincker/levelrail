import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import type { Domain } from '../../queries/domains'
import type { Monitor } from '../../types/monitor'
import { CheckAllDomainsButton } from '../domains/CheckAllDomains'
import { LicenseBlockFix } from '../policy/LicenseBlockFix'
import { PauseAllMonitors } from './PauseAllMonitors'

const m = vi.hoisted(() => ({
  update: vi.fn(),
  diagnose: vi.fn(),
  root: true,
}))

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, o?: object) => (o ? `${key} ${JSON.stringify(o)}` : key),
  }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
}))
vi.mock('../../queries/monitors', () => ({
  useUpdateMonitor: () => ({ mutateAsync: m.update }),
}))
vi.mock('../../queries/domainDiagnose', () => ({
  fetchDiagnosis: m.diagnose,
}))
vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => m.root }),
}))
vi.mock('../policy/AllowDialog', () => ({
  AllowDialog: ({ app }: { app: string }) => <p>allow {app}</p>,
}))

beforeEach(() => {
  vi.clearAllMocks()
  window.localStorage.clear()
  m.root = true
})

describe('bulk actions and notices', () => {
  it('pauses each enabled monitor once and lists the failures', async () => {
    m.update.mockImplementation(({ id }: { id: string }) =>
      id === 'b' ? Promise.reject(new Error('nope')) : Promise.resolve(),
    )
    const monitors = [
      { id: 'a', name: 'A', enabled: true },
      { id: 'b', name: 'B', enabled: true },
      { id: 'c', name: 'C', enabled: false },
    ] as Monitor[]
    render(<PauseAllMonitors monitors={monitors} />)
    await userEvent.click(screen.getByRole('button', { name: 'bulk.pauseAll' }))
    await userEvent.click(
      within(screen.getByRole('dialog')).getByRole('button', {
        name: 'bulk.pauseAll',
      }),
    )
    expect(await screen.findByRole('alert')).toHaveTextContent('nope')
    expect(m.update.mock.calls).toEqual([
      [{ id: 'a', input: { enabled: false } }],
      [{ id: 'b', input: { enabled: false } }],
    ])
  })

  it('checks each manual domain once and shows the failed ones', async () => {
    m.diagnose.mockImplementation((d: string) =>
      d === 'bad.test'
        ? Promise.reject(new Error('lookup failed'))
        : Promise.resolve({ status: 'ready', checks: [] }),
    )
    const domains = [
      { domain: 'ok.test' },
      { domain: 'bad.test' },
      { domain: 'auto.test', automatic: true },
    ] as Domain[]
    render(<CheckAllDomainsButton domains={domains} />)
    await userEvent.click(screen.getByRole('button'))
    expect(await screen.findByText('lookup failed')).toBeInTheDocument()
    expect(m.diagnose.mock.calls.map((c) => c[0] as string)).toEqual([
      'ok.test',
      'bad.test',
    ])
  })

  it('offers the license override to root only', async () => {
    m.root = false
    const { unmount } = render(<LicenseBlockFix appName="web" />)
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
    unmount()
    m.root = true
    render(<LicenseBlockFix appName="web" />)
    await userEvent.click(screen.getByRole('button'))
    expect(screen.getByText('allow web')).toBeInTheDocument()
  })
})
