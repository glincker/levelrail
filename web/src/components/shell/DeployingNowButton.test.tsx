import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import commonEn from '../../locales/en/common.json'
import type { Deployment } from '../../types/deployment'
import { DeployingNowButton } from './DeployingNowButton'

const lane = vi.hoisted(() => ({
  rows: [] as unknown[],
  interval: 0,
  stream: vi.fn(),
}))

vi.mock('@tanstack/react-query', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-query')>()),
  useQuery: (options: { refetchInterval: number }) => {
    lane.interval = options.refetchInterval
    return { data: lane.rows }
  },
}))
vi.mock('../../hooks/useDeploymentsStream', () => ({
  useDeploymentsStream: lane.stream,
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    search,
  }: {
    children: React.ReactNode
    search: { d: string }
  }) => <a href={`/deployments?d=${search.d}`}>{children}</a>,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['common'],
  defaultNS: 'common',
  resources: { en: { common: commonEn } },
  interpolation: { escapeValue: false },
})

const row = (id: string, app: string): Partial<Deployment> => ({
  id,
  app,
  status: 'building',
  started_at: new Date().toISOString(),
  duration_ms: null,
  steps: {
    done: 1,
    running: 1,
    failed: 0,
    items: [{ name: 'building', state: 'running' }],
  },
})

const renderButton = () =>
  render(
    <I18nextProvider i18n={i18n}>
      <DeployingNowButton />
    </I18nextProvider>,
  )

describe('DeployingNowButton', () => {
  it('renders nothing when no deploy is running', () => {
    lane.rows = []
    const { container } = renderButton()
    expect(container).toBeEmptyDOMElement()
  })

  it('lists each running deploy with a link to it', async () => {
    lane.rows = [row('d1', 'api'), row('d2', 'web')]
    renderButton()
    expect(lane.interval).toBeGreaterThan(0)
    expect(lane.stream).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Deploying now: 2' }))
    const links = await screen.findAllByRole('link')
    expect(links.map((l) => l.getAttribute('href'))).toEqual([
      '/deployments?d=d1',
      '/deployments?d=d2',
    ])
    expect(links[0]).toHaveTextContent('api')
    expect(lane.stream).toHaveBeenCalled()
  })
})
