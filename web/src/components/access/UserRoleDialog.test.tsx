import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Suspense } from 'react'
import { UserRoleDialog } from './UserRoleDialog'
import accessEn from '../../locales/en/access.json'
import { roleKeys } from '../../queries/roles'
import { userAccessKeys } from '../../queries/userAccess'
import type { RoleResource } from '../../queries/roles'
import type { UserResource } from '../../queries/users'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['access'],
  defaultNS: 'access',
  resources: { en: { access: accessEn } },
})

const user: UserResource = {
  id: 'user_1',
  email: 'g@example.com',
  display_name: 'G',
  has_password: true,
  providers: [],
  abilities: ['read'],
  role: 'viewer',
  role_id: 'role_viewer',
  role_expires_at: '2030-01-01T00:00:00Z',
  is_first_user: false,
  created_at: '2026-10-01T00:00:00Z',
  disabled: false,
  must_change_password: false,
}

const roles: RoleResource[] = [
  {
    id: 'role_viewer',
    name: 'viewer',
    description: '',
    abilities: ['read'],
    visibility: 'granted',
    builtin: true,
    user_count: 1,
  },
  {
    id: 'role_ops',
    name: 'ops',
    description: '',
    abilities: ['read'],
    visibility: 'all',
    builtin: false,
    user_count: 0,
  },
]

function renderDialog(target: UserResource, roleList: RoleResource[]) {
  const fetchMock = vi.fn<
    (url: string, init?: RequestInit) => Promise<Response>
  >((url) => {
    const body = url.endsWith('/role')
      ? target
      : url.endsWith('/environment-grants')
        ? { environment_ids: ['env_1'] }
        : url.endsWith('/roles')
          ? roleList
          : []
    return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }))
  })
  vi.stubGlobal('fetch', fetchMock)
  const qc = new QueryClient()
  qc.setQueryData(roleKeys.list(), roleList)
  qc.setQueryData(userAccessKeys.grants(target.id), ['env_1'])
  render(
    <QueryClientProvider client={qc}>
      <I18nextProvider i18n={testI18n}>
        <Suspense fallback={null}>
          <UserRoleDialog
            user={target}
            controlled={{ open: true, onOpenChange: () => undefined }}
          />
        </Suspense>
      </I18nextProvider>
    </QueryClientProvider>,
  )
  const writes = () =>
    fetchMock.mock.calls
      .filter(([, init]) => init?.method === 'PUT')
      .map(([url, init]) => [url, init?.body])
  return { ui: userEvent.setup(), writes }
}

async function choose(
  ui: ReturnType<typeof userEvent.setup>,
  field: string,
  option: string,
) {
  await ui.click(screen.getByRole('combobox', { name: field }))
  await ui.click(await screen.findByRole('option', { name: option }))
}

const saveButton = () => screen.getByRole('button', { name: 'Save' })

const grantsWrite = [
  '/api/v1/users/user_1/environment-grants',
  JSON.stringify({ environment_ids: ['env_1'] }),
]

function roleWrite(body: { role_id: string; expires_in?: string }) {
  return ['/api/v1/users/user_1/role', JSON.stringify(body)]
}

describe('UserRoleDialog duration', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('writes only grants when keeping a running expiry', async () => {
    const { ui, writes } = renderDialog(user, roles)
    expect(screen.getByText(/Temporary until/)).toBeInTheDocument()
    expect(
      screen.getByRole('combobox', { name: 'Duration' }),
    ).toHaveTextContent('Keep current expiry')
    await ui.click(saveButton())
    await waitFor(() => {
      expect(writes()).toEqual([grantsWrite])
    })
  })

  it('has nothing to save when keeping a role without grants', () => {
    renderDialog({ ...user, role_id: 'role_ops' }, roles)
    expect(saveButton()).toBeDisabled()
  })

  it('needs an explicit duration when the role changes', async () => {
    const { ui, writes } = renderDialog(user, roles)
    await choose(ui, 'Role', 'ops')
    expect(saveButton()).toBeDisabled()
    expect(screen.getByText(/Choose a duration/)).toBeInTheDocument()
    await choose(ui, 'Duration', '8 hours')
    await ui.click(saveButton())
    await waitFor(() => {
      expect(writes()).toEqual([
        roleWrite({ role_id: 'role_ops', expires_in: '8h' }),
      ])
    })
  })

  it('ends the expiry only when permanent is chosen', async () => {
    const { ui, writes } = renderDialog(user, roles)
    await choose(ui, 'Duration', 'Permanent')
    await ui.click(saveButton())
    await waitFor(() => {
      expect(writes()).toEqual([
        roleWrite({ role_id: 'role_viewer' }),
        grantsWrite,
      ])
    })
  })

  it('does not offer keep without a running grant', async () => {
    const { ui } = renderDialog({ ...user, role_expires_at: undefined }, roles)
    await ui.click(screen.getByRole('combobox', { name: 'Duration' }))
    await screen.findByRole('option', { name: 'Permanent' })
    expect(
      screen.queryByRole('option', { name: 'Keep current expiry' }),
    ).not.toBeInTheDocument()
  })
})
