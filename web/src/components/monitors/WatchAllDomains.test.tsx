import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/healthFix.json'
import { domainsQueryOptions, type Domain } from '../../queries/domains'
import type { Monitor } from '../../types/monitor'
import { WatchAllDomains } from './WatchAllDomains'

const create = vi.fn().mockRejectedValue(new Error('limit reached'))
vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => true }),
}))
vi.mock('../../queries/runtimeSettings', () => ({
  useSetRuntimeSetting: () => ({ mutateAsync: vi.fn() }),
}))
vi.mock('../../queries/monitors', () => ({
  useCreateMonitor: () => ({ mutateAsync: create }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { healthFix: en } },
  initAsync: false,
})

describe('WatchAllDomains', () => {
  it('lists only unwatched hosts and stops on the first refusal', async () => {
    const client = new QueryClient({
      defaultOptions: { queries: { staleTime: Infinity } },
    })
    client.setQueryData(
      domainsQueryOptions().queryKey,
      ['a.test', 'b.test', 'c.test', '*.d.test', 'pr.test'].map(
        (domain) => ({ domain, preview: domain === 'pr.test' }) as Domain,
      ),
    )
    const monitor = { kind: 'http', url: 'https://a.test/health' } as Monitor
    render(
      <QueryClientProvider client={client}>
        <I18nextProvider i18n={i18n}>
          <WatchAllDomains monitors={[monitor]} />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    await userEvent.click(
      screen.getByRole('button', { name: 'Watch 2 domains' }),
    )
    expect(screen.getByText('Skipped (preview): pr.test')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Add monitors' }))
    expect(
      await screen.findByText('Stopped at b.test: limit reached'),
    ).toBeInTheDocument()
    expect(create).toHaveBeenCalledTimes(1)
  })
})
