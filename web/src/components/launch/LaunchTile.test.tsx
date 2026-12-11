import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import type { ReactNode } from 'react'
import { initReactI18next } from 'react-i18next'
import { expect, it, vi } from 'vitest'
import enLaunch from '../../locales/en/launch.json'
import { appNetworkKeys } from '../../queries/appNetwork'
import type { AppListEntry } from '../../types/appDetail'
import { LaunchTile } from './LaunchTile'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
}))
vi.mock('../apps/AsleepStatus', () => ({ AppStatusText: () => null }))

void i18next.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { launch: enLaunch } },
})

it('opens an app with no domain at its automatic URL', () => {
  const client = new QueryClient({
    defaultOptions: { queries: { staleTime: Infinity } },
  })
  client.setQueryData(appNetworkKeys.detail('web'), {
    container_port: 80,
    running: true,
    fallback_url: 'https://web.203-0-113-5.sslip.io',
  })
  const app = { name: 'web', image: 'nginx' } as AppListEntry
  render(
    <QueryClientProvider client={client}>
      <ul>
        <LaunchTile app={app} />
      </ul>
    </QueryClientProvider>,
  )
  expect(screen.getByText('web.203-0-113-5.sslip.io')).toBeTruthy()
  expect(
    document.querySelector('a[target="_blank"]')?.getAttribute('href'),
  ).toBe('https://web.203-0-113-5.sslip.io')
})
