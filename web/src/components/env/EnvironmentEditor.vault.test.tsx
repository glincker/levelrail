import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { EnvironmentEditor } from './EnvironmentEditor'
import envEditorEn from '../../locales/en/envEditor.json'
import type { AppDetail } from '../../types/appDetail'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    useNavigate: () => vi.fn(),
    Link: ({
      children,
      to,
      ...rest
    }: {
      children?: ReactNode
      to?: string
    } & AnchorHTMLAttributes<HTMLAnchorElement>) => (
      <a href={to} {...rest}>
        {children}
      </a>
    ),
  }
})

vi.mock('../HelpLink', () => ({ HelpLink: () => null }))

const abilities = vi.hoisted(() => ({ list: [] as string[] }))
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({
    role: 'custom',
    can: (ability: string) => abilities.list.includes(ability),
  }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['envEditor'],
  defaultNS: 'envEditor',
  resources: { en: { envEditor: envEditorEn } },
  interpolation: { escapeValue: false },
})

const app: AppDetail = {
  name: 'demo',
  image: 'demo:1',
  port: 3000,
  strategy: 'rolling',
  bind_address: 'private',
  replicas: 1,
  suspended: false,
  env_dirty: false,
  env: {},
  vault_env: { API_TOKEN: { path: 'app/demo', key: 'token' } },
  secret_env: ['DB_PASSWORD'],
}

function json(body: unknown, status = 200): Response {
  return new Response(status === 204 ? null : JSON.stringify(body), { status })
}

function mockServer({ locked = false, connected = true, putError = '' } = {}) {
  const calls: { key: string; body?: string }[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = input instanceof Request ? input.url : String(input)
      const key = `${init?.method ?? 'GET'} ${url.split('?')[0] ?? url}`
      calls.push({ key, body: init?.body as string | undefined })
      if (key === 'GET /api/v1/apps/demo/secrets')
        return Promise.resolve(
          json([{ key: 'DB_PASSWORD', locked, updated_at: '', stale: false }]),
        )
      if (key === 'GET /api/v1/settings/vault')
        return Promise.resolve(
          json({ enabled: connected, has_credential: connected }),
        )
      if (key === 'GET /api/v1/apps/demo/secret-files')
        return Promise.resolve(json({ mount_dir: '/run/secrets', keys: [] }))
      if (key === 'GET /api/v1/apps/demo/env/bound')
        return Promise.resolve(json([]))
      if (key.startsWith('PUT /api/v1/apps/demo/vault-env/'))
        return Promise.resolve(
          putError
            ? json({ error: putError }, 403)
            : json({ path: 'app/demo', key: 'url' }),
        )
      if (init?.method === 'DELETE' || key.endsWith('/lock'))
        return Promise.resolve(json(null, 204))
      return Promise.resolve(json({}))
    }),
  )
  return calls
}

function renderEditor() {
  render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <EnvironmentEditor app={app} />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

async function openMenu(user: ReturnType<typeof userEvent.setup>, key: string) {
  await user.click(
    await screen.findByRole('button', { name: `Actions for ${key}` }),
  )
}

async function fillVaultDialog(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole('button', { name: 'From Vault' }))
  await user.type(await screen.findByLabelText('Variable name'), 'DB_URL')
  await user.type(screen.getByLabelText('Vault path'), 'app/demo')
  await user.type(screen.getByLabelText('Field'), 'url')
  await user.click(screen.getByRole('button', { name: 'Add' }))
}

afterEach(() => {
  vi.unstubAllGlobals()
  abilities.list = []
})

describe('EnvironmentEditor Vault and lock controls', () => {
  it('points a new variable at Vault', async () => {
    abilities.list = ['write']
    const calls = mockServer()
    const user = userEvent.setup()
    renderEditor()
    await fillVaultDialog(user)
    await waitFor(() => {
      expect(
        calls.find((c) => c.key === 'PUT /api/v1/apps/demo/vault-env/DB_URL')
          ?.body,
      ).toBe(JSON.stringify({ path: 'app/demo', key: 'url' }))
    })
  })

  it("shows the server's refusal in the dialog", async () => {
    abilities.list = ['write']
    mockServer({ putError: 'only root can set this path' })
    const user = userEvent.setup()
    renderEditor()
    await fillVaultDialog(user)
    expect(
      await screen.findByText(/only root can set this path/),
    ).toBeInTheDocument()
  })

  it('links to settings when Vault is not connected', async () => {
    abilities.list = ['write']
    mockServer({ connected: false })
    const user = userEvent.setup()
    renderEditor()
    await user.click(screen.getByRole('button', { name: 'From Vault' }))
    expect(
      await screen.findByRole('link', { name: 'Connect Vault' }),
    ).toHaveAttribute('href', '/settings/vault')
  })

  it('removes a Vault reference only after a confirm', async () => {
    abilities.list = ['write']
    const calls = mockServer()
    const user = userEvent.setup()
    renderEditor()
    await openMenu(user, 'API_TOKEN')
    await user.click(await screen.findByRole('menuitem', { name: 'Remove' }))
    const gone = 'DELETE /api/v1/apps/demo/vault-env/API_TOKEN'
    expect(calls.some((c) => c.key === gone)).toBe(false)
    await user.click(
      await screen.findByRole('button', { name: 'Remove reference' }),
    )
    await waitFor(() => {
      expect(calls.some((c) => c.key === gone)).toBe(true)
    })
  })

  it('unlocks a secret only after a confirm', async () => {
    abilities.list = ['write:sensitive']
    const calls = mockServer({ locked: true })
    const user = userEvent.setup()
    renderEditor()
    await screen.findByText('Locked')
    await openMenu(user, 'DB_PASSWORD')
    await user.click(await screen.findByRole('menuitem', { name: 'Unlock' }))
    const post = 'POST /api/v1/apps/demo/secrets/DB_PASSWORD/lock'
    expect(calls.some((c) => c.key === post)).toBe(false)
    await user.click(
      await screen.findByRole('button', { name: 'Unlock secret' }),
    )
    await waitFor(() => {
      expect(calls.find((c) => c.key === post)?.body).toBe(
        JSON.stringify({ locked: false }),
      )
    })
  })

  it('hides Vault and lock controls without the ability', async () => {
    mockServer({ locked: true })
    const user = userEvent.setup()
    renderEditor()
    await screen.findByText('Locked')
    expect(
      screen.queryByRole('button', { name: 'From Vault' }),
    ).not.toBeInTheDocument()
    await openMenu(user, 'DB_PASSWORD')
    await screen.findByRole('menuitem', { name: 'Remove' })
    expect(
      screen.queryByRole('menuitem', { name: 'Unlock' }),
    ).not.toBeInTheDocument()
  })
})
