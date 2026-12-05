import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import type { ReactNode } from 'react'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import fleetEn from '../../locales/en/templateFleet.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import TemplateUpgradeFleetCard from './TemplateUpgradeFleetCard'
import { versionChanges } from './versionChanges'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
}))
vi.mock('../../hooks/useCanDeploy', () => ({ useCanDeploy: () => true }))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['templateFleet'],
  defaultNS: 'templateFleet',
  resources: { en: { templateFleet: fleetEn } },
  interpolation: { escapeValue: false },
})

afterEach(() => {
  vi.unstubAllGlobals()
})

const fleet = {
  apps: [
    {
      app_id: 'blog',
      template_id: 'ghost',
      from_version: 'web=ghost:5.1.0',
      to_version: 'web=ghost:5.1.1',
      risk: 'low',
      automatic: true,
      bulk_eligible: true,
    },
  ],
  recent_runs: [
    { app_id: 'wiki', state: 'interrupted', from_revision: 1, to_revision: 2 },
  ],
  bulk_max_apps: 10,
}

describe('TemplateUpgradeFleetCard', () => {
  it('lists upgrades and runs, and bulk applies only after the dry run', async () => {
    const bodies: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (!url.endsWith('/bulk')) {
          return Promise.resolve(new Response(JSON.stringify(fleet)))
        }
        bodies.push(init?.body as string)
        const dry = bodies.length === 1
        return Promise.resolve(
          new Response(
            JSON.stringify({
              dry_run: dry,
              confirm_token: dry ? 'tok' : undefined,
              results: [
                { app_id: 'blog', status: dry ? 'planned' : 'started' },
              ],
            }),
          ),
        )
      }),
    )
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <I18nextProvider i18n={testI18n}>
          <TemplateUpgradeFleetCard />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    expect(await screen.findByText('Interrupted')).toBeInTheDocument()
    expect(screen.getByText('ghost:5.1.0 -> ghost:5.1.1')).toBeInTheDocument()
    const bulk = { name: 'Upgrade 1 low risk app' }
    await user.click(screen.getByRole('button', bulk))
    expect(await screen.findByText('blog: will upgrade')).toBeInTheDocument()
    // The dialog makes the page behind it inert, so only its confirm button is reachable.
    await user.click(screen.getByRole('button', bulk))
    expect(await screen.findByText('1 upgrade started')).toBeInTheDocument()
    await waitFor(() => {
      expect(bodies).toHaveLength(2)
    })
    expect(JSON.parse(bodies[0] ?? '{}')).toEqual({
      apps: ['blog'],
      dry_run: true,
    })
    expect(JSON.parse(bodies[1] ?? '{}')).toEqual({
      apps: ['blog'],
      dry_run: false,
      confirm_token: 'tok',
    })
  })

  it('reports only the images that moved', () => {
    expect(versionChanges('a=x:1,b=y:1', 'a=x:1,b=y:2,c=z:1')).toBe(
      'y:1 -> y:2, z:1',
    )
  })
})
