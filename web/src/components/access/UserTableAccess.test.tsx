import { Suspense } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { UserTable } from '../UserTable'
import accessEn from '../../locales/en/access.json'
import settingsEn from '../../locales/en/settings.json'
import { roleKeys } from '../../queries/roles'
import type { UserResource } from '../../queries/users'

const state = { root: true, features: ['access-roles'] as string[] }

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => state.root }))
vi.mock('../../hooks/useExperimental', () => ({
  useExperimentalFeatures: () => state.features,
}))
vi.mock('../../hooks/useAuthUsername', () => ({
  useAuthUsername: () => 'admin@example.com',
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['access', 'settings'],
  defaultNS: 'access',
  resources: { en: { access: accessEn, settings: settingsEn } },
})

const users: UserResource[] = [
  {
    id: 'user_1',
    email: 'g@example.com',
    display_name: 'G',
    has_password: true,
    providers: [],
    abilities: ['read'],
    role: 'guest',
    role_id: 'role_guest',
    is_first_user: false,
    created_at: '2026-10-01T00:00:00Z',
    disabled: false,
    must_change_password: false,
  },
]

function renderTable(rows = users) {
  const qc = new QueryClient()
  qc.setQueryData(roleKeys.list(), [])
  return render(
    <QueryClientProvider client={qc}>
      <I18nextProvider i18n={testI18n}>
        <Suspense fallback={null}>
          <UserTable users={rows} />
        </Suspense>
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

async function openRowActions(rows = users) {
  const user = userEvent.setup()
  renderTable(rows)
  await user.click(
    screen.getByRole('button', { name: 'Actions for g@example.com' }),
  )
  await screen.findByRole('menu')
  return user
}

describe('UserTable role assignment', () => {
  beforeEach(() => {
    state.root = true
    state.features = ['access-roles']
  })

  it('offers Change role to a root user when access-roles is on', async () => {
    await openRowActions()
    expect(
      screen.getByRole('menuitem', { name: 'Change role' }),
    ).toBeInTheDocument()
    expect(screen.getByText('Guest')).toBeInTheDocument()
  })

  it('hides Change role when the flag is off', async () => {
    state.features = []
    await openRowActions()
    expect(
      screen.queryByRole('menuitem', { name: 'Change role' }),
    ).not.toBeInTheDocument()
  })

  it('hides Change role from a non-root user', async () => {
    state.root = false
    await openRowActions()
    expect(
      screen.queryByRole('menuitem', { name: 'Change role' }),
    ).not.toBeInTheDocument()
  })
})

describe('UserTable last sign-in', () => {
  it('labels it, including for an account that never signed in', () => {
    renderTable()
    expect(screen.getByText(/Last sign-in: Never/)).toBeInTheDocument()
  })
})

describe('UserTable enable account', () => {
  beforeEach(() => {
    state.root = true
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })
  const disabled = users.map((u) => ({ ...u, disabled: true }))

  it('enables a disabled account after a confirmation', async () => {
    const sent: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'POST') sent.push(url)
        return Promise.resolve(
          new Response(JSON.stringify(users[0]), {
            headers: { 'Content-Type': 'application/json' },
          }),
        )
      }),
    )
    const user = await openRowActions(disabled)
    await user.click(screen.getByRole('menuitem', { name: 'Enable account' }))
    expect(
      await screen.findByText(/Tokens, sessions, invites, teams/),
    ).toBeInTheDocument()
    expect(sent).toEqual([])
    await user.click(screen.getByRole('button', { name: 'Enable account' }))
    await vi.waitFor(() => {
      expect(sent).toEqual(['/api/v1/users/user_1/enable'])
    })
  })

  it('does not offer it for an active account', async () => {
    await openRowActions()
    expect(
      screen.queryByRole('menuitem', { name: 'Enable account' }),
    ).not.toBeInTheDocument()
  })

  it('hides it from a non-root user', async () => {
    state.root = false
    await openRowActions(disabled)
    expect(
      screen.queryByRole('menuitem', { name: 'Enable account' }),
    ).not.toBeInTheDocument()
  })
})
