import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { InviteMemberDialog } from './InviteMemberDialog'
import { roleKeys, type RoleResource } from '../queries/roles'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AllI18n } from '@/test/allI18n'

// The created view links to email settings; no router is mounted here.
vi.mock('@tanstack/react-router', async (original) => ({
  ...(await original<typeof import('@tanstack/react-router')>()),
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))

const ROLES: RoleResource[] = [
  { name: 'admin', description: 'Every ability.', abilities: ['root'] },
  {
    name: 'operator',
    description: 'Deploy and manage.',
    abilities: ['read', 'read:sensitive', 'write', 'deploy'],
  },
  { name: 'viewer', description: 'Read-only.', abilities: ['read'] },
]

afterEach(() => {
  vi.unstubAllGlobals()
})

function renderDialog() {
  const qc = createTestQueryClient()
  qc.setQueryData(roleKeys.list(), ROLES)
  return render(
    <QueryClientProvider client={qc}>
      <AllI18n>
        <InviteMemberDialog callerAbilities={['root']} />
      </AllI18n>
    </QueryClientProvider>,
  )
}

describe('InviteMemberDialog', () => {
  it('submits the least privileged role as is after only the email', async () => {
    const bodies: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method === 'POST') bodies.push(init.body as string)
        return Promise.resolve({
          ok: true,
          status: 201,
          json: () =>
            Promise.resolve({
              email: 'a@example.com',
              link: '/accept?t=x',
              expires_at: '2030-01-01T00:00:00Z',
            }),
        } as unknown as Response)
      }),
    )
    const user = userEvent.setup()
    renderDialog()
    await user.click(screen.getByRole('button', { name: /Invite member/ }))
    const dialog = screen.getByRole('dialog')
    expect(within(dialog).getByRole('radio', { name: /Viewer/ })).toBeChecked()
    expect(
      within(dialog).getByRole('radio', { name: /Admin/ }),
    ).not.toBeChecked()
    await user.type(within(dialog).getByLabelText('Email'), 'a@example.com')
    await user.click(
      within(dialog).getByRole('button', { name: 'Send invite' }),
    )
    await waitFor(() => {
      expect(bodies.length).toBe(1)
    })
    expect(JSON.parse(bodies[0] ?? '{}')).toEqual({
      email: 'a@example.com',
      role: 'viewer',
    })
    expect(
      await screen.findByRole('button', { name: 'Copy link' }),
    ).toBeInTheDocument()
    expect(screen.getByRole('note')).toHaveTextContent('plain HTTP')
  })

  it('counts only sendable addresses and names the rest', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve({
          ok: true,
          status: 200,
          json: () =>
            Promise.resolve(
              url.endsWith('/invites') ? [] : [{ email: 'M@x.io' }],
            ),
        } as unknown as Response),
      ),
    )
    const user = userEvent.setup()
    renderDialog()
    await user.click(screen.getByRole('button', { name: /Invite member/ }))
    await user.type(
      screen.getByLabelText('Email'),
      'a@x.io, A@x.io, m@x.io, b@x.io nope',
    )
    expect(
      await screen.findByRole('button', { name: 'Invite 2 people' }),
    ).toBeEnabled()
    expect(screen.getByText('Already a member: m@x.io')).toBeInTheDocument()
    expect(screen.getByText('Line 1 not sent: nope')).toBeInTheDocument()
    await user.click(screen.getByRole('radio', { name: /Admin/ }))
    expect(
      screen.getByRole('button', { name: 'Invite 2 admins' }),
    ).toBeEnabled()
  })

  it('keeps the full role picker under Advanced', async () => {
    const user = userEvent.setup()
    renderDialog()
    await user.click(screen.getByRole('button', { name: /Invite member/ }))
    expect(screen.queryByRole('combobox', { name: 'Role' })).toBeNull()
    await user.click(screen.getByRole('button', { name: 'Advanced' }))
    expect(screen.getByRole('combobox', { name: 'Role' })).toBeInTheDocument()
  })
})
