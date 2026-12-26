import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { NextActionCard } from './NextActionCard'
import fixitEn from '../../locales/en/fixit.json'
import settingsEn from '../../locales/en/settings.json'
import { commandText } from '@/test/commandText'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('../../hooks/useBrand', () => ({
  useBrand: () => ({ Name: 'Acme', DocsURL: '' }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['settings', 'fixit'],
  defaultNS: 'settings',
  resources: { en: { settings: settingsEn, fixit: fixitEn } },
  interpolation: { escapeValue: false },
})

function renderCard(host: unknown) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () =>
          Promise.resolve(
            url.endsWith('/firewall/host') ? host : { fixes: [] },
          ),
      } as Response),
    ),
  )
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <NextActionCard check={undefined} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('NextActionCard', () => {
  it.each([
    ['nftables', 'nft list ruleset'],
    ['iptables', 'iptables -S'],
    ['firewalld', 'firewall-cmd --list-all'],
  ])('shows %s guidance under Fix via CLI', async (backend, cmd) => {
    renderCard({
      installed: false,
      active: true,
      managed: false,
      backend,
      required: [],
      commands: [cmd],
    })
    expect(await screen.findByText(/only manages ufw/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Re-check' })).toBeInTheDocument()
    const cli = screen.getByRole('group', { name: 'Fix via CLI' })
    expect(cli).toContainElement(screen.getByText(commandText(cmd)))
    expect(screen.queryByText(commandText(/ufw /))).toBeNull()
  })

  it('offers to turn the firewall on when it is off', async () => {
    renderCard({ installed: true, active: false, required: [], commands: [] })
    expect(
      await screen.findByRole('button', { name: 'Turn on firewall' }),
    ).toBeInTheDocument()
  })

  it('stays hidden when the firewall is on and nothing is wrong', async () => {
    renderCard({ installed: true, active: true, required: [], commands: [] })
    await vi.waitFor(() => expect(fetch).toHaveBeenCalled())
    expect(screen.queryByText('Next step')).toBeNull()
  })
})
