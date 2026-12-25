import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import commonEn from '../../locales/en/common.json'
import lifecycleEn from '../../locales/en/lifecycle.json'
import { DeleteAppDialog } from '../DeleteAppDialog'
import { RemovalLeftovers } from './RemovalPlan'

vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  useNavigate: () => vi.fn(),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['common', 'lifecycle'],
  defaultNS: 'common',
  resources: { en: { common: commonEn, lifecycle: lifecycleEn } },
  interpolation: { escapeValue: false },
})

function openDialog(planStatus: number, plan: unknown) {
  const deletes: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'DELETE') {
        deletes.push(url)
        return Promise.resolve(new Response(null, { status: 204 }))
      }
      if (url.endsWith('/backups/coverage'))
        return Promise.resolve(
          new Response(
            JSON.stringify({ resources: [], defaults: { retain_days: 7 } }),
          ),
        )
      if (url.endsWith('/removal-plan'))
        return Promise.resolve(
          new Response(JSON.stringify(plan), { status: planStatus }),
        )
      return Promise.resolve(new Response('{}', { status: 200 }))
    }),
  )
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <I18nextProvider i18n={testI18n}>
        <DeleteAppDialog name="web" control={{ open: true }} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  return deletes
}

async function confirmDelete(user: ReturnType<typeof userEvent.setup>) {
  await user.type(screen.getByRole('textbox'), 'web')
  const button = screen.getByRole('button', {
    name: testI18n.t('deleteApp.confirm', { name: 'web' }),
  })
  await waitFor(() => {
    expect(button).toBeEnabled()
  })
  await user.click(button)
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('RemovalPlan in the delete dialog', () => {
  it('removes nothing extra unless chosen and sends the choice', async () => {
    const user = userEvent.setup()
    const deletes = openDialog(200, {
      groups: [
        {
          kind: 'webhook',
          allowed: true,
          items: [
            {
              name: 'https://x/hook',
              removable: false,
              reason: 'added_by_hand',
            },
          ],
        },
        {
          kind: 'alerts',
          allowed: true,
          items: [{ id: 'r1', name: 'high cpu', removable: true }],
        },
      ],
      used_by: [{ app: 'shop', kind: 'variable', detail: 'API_URL' }],
      used_by_hidden: 2,
    })
    const alerts = await screen.findByRole('checkbox', {
      name: lifecycleEn.removal.kind.alerts,
    })
    expect(alerts).not.toBeChecked()
    expect(
      screen.queryByRole('checkbox', {
        name: lifecycleEn.removal.kind.webhook,
      }),
    ).not.toBeInTheDocument()
    expect(
      screen.getByText(lifecycleEn.removal.reason.added_by_hand),
    ).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'shop' })).toBeInTheDocument()

    await user.click(alerts)
    await confirmDelete(user)
    await waitFor(() => {
      expect(deletes).toEqual(['/api/v1/apps/web?cleanup=alerts'])
    })
  })

  it('still allows a plain delete when the plan cannot be read', async () => {
    const user = userEvent.setup()
    const deletes = openDialog(500, { error: 'boom' })
    expect(
      await screen.findByText(lifecycleEn.removal.loadFailed),
    ).toBeInTheDocument()
    await confirmDelete(user)
    await waitFor(() => {
      expect(deletes).toEqual(['/api/v1/apps/web'])
    })
  })

  it('links a leftover webhook only to a web address', () => {
    render(
      <I18nextProvider i18n={testI18n}>
        <RemovalLeftovers
          results={[
            {
              app: 'web',
              kind: 'webhook',
              name: 'a',
              detail: 'https://github.com/acme/web.git',
              state: 'unclear',
              reason: 'unconfirmed',
            },
            {
              app: 'api',
              kind: 'webhook',
              name: 'b',
              detail: 'ssh://git@host/acme/api.git',
              state: 'kept',
            },
          ]}
        />
      </I18nextProvider>,
    )
    expect(screen.getAllByRole('link')).toHaveLength(1)
  })
})
