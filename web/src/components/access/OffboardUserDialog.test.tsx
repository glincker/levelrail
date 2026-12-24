import type { ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import accessEn from '../../locales/en/access.json'
import commonEn from '../../locales/en/common.json'
import type {
  OffboardingBlocker,
  UserOffboardingPlan,
} from '../../queries/userOffboarding'
import type { UserResource } from '../../queries/users'
import OffboardUserDialog from './OffboardUserDialog'

const router = vi.hoisted(() => ({
  blocker:
    vi.fn<
      (opts: {
        disabled: boolean
        shouldBlockFn: (args: { next: { pathname: string } }) => boolean
      }) => void
    >(),
}))
vi.mock('@tanstack/react-router', () => ({
  useBlocker: router.blocker,
  Link: ({ to, children }: { to: string; children: ReactNode }) => (
    <a href={to}>{children}</a>
  ),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['access', 'common'],
  defaultNS: 'access',
  resources: { en: { access: accessEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

const user: UserResource = {
  id: 'user_1',
  email: 'pat@example.com',
  display_name: 'Pat',
  has_password: true,
  providers: [],
  abilities: ['read'],
  is_first_user: false,
  created_at: '2026-10-01T00:00:00Z',
  disabled: false,
  must_change_password: false,
}

function planWith(...blockers: OffboardingBlocker[]): UserOffboardingPlan {
  return {
    user: {
      id: 'user_1',
      email: 'pat@example.com',
      display_name: 'Pat',
      abilities: ['read'],
      disabled: false,
    },
    memberships: [{ team_id: 'org_1', team_name: 'Web', role: 'developer' }],
    tokens: [{ id: 'tok_1', name: 'ci', kind: 'user' }],
    sessions: [],
    invites: [],
    mailboxes: [{ address: 'pat@example.test', team_id: 'org_1' }],
    stops: [{ kind: 'pipeline', id: 'pl_1', name: 'release', target: 'shop' }],
    stays: [],
    not_tracked: ['scheduled_tasks', 'node_join_tokens'],
    blockers,
    can_remove: blockers.length === 0,
    can_disable: blockers.every((b) => b.removal_only),
    plan_hash: 'h1',
  }
}

function setup(
  plan: UserOffboardingPlan,
  post: { status: number; body: unknown } = {
    status: 200,
    body: {
      user_id: 'user_1',
      email: 'pat@example.com',
      outcome: 'removed',
      steps: [{ step: 'tokens', status: 'done', count: 1 }],
    },
  },
) {
  const sent: unknown[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) => {
      const write = init?.method === 'POST'
      if (write) sent.push(JSON.parse(init.body as string))
      return Promise.resolve(
        new Response(JSON.stringify(write ? post.body : plan), {
          status: write ? post.status : 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
    }),
  )
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <OffboardUserDialog user={user} onClose={vi.fn()} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  return sent
}

describe('OffboardUserDialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows the plan and sends the reviewed hash after the email is typed', async () => {
    const actor = userEvent.setup()
    const sent = setup(planWith())
    expect(
      await screen.findByText(
        'Pipeline with privileged steps: release on shop',
      ),
    ).toBeInTheDocument()
    expect(screen.getByText('pat@example.test')).toBeInTheDocument()
    expect(
      screen.getByText('Open server join commands. Check them under Servers.'),
    ).toBeInTheDocument()
    const confirm = screen.getByRole('button', {
      name: 'End access and remove',
    })
    expect(confirm).toBeDisabled()
    await actor.type(
      screen.getByLabelText('Type pat@example.com to confirm'),
      'pat@example.com',
    )
    await actor.click(confirm)
    expect(
      await screen.findByText('pat@example.com is removed and has no access.'),
    ).toBeInTheDocument()
    expect(sent).toEqual([{ plan_hash: 'h1', keep_user: false }])
    const guard = router.blocker.mock.lastCall?.[0]
    expect(guard?.shouldBlockFn({ next: { pathname: '/login' } })).toBe(false)
    expect(guard?.shouldBlockFn({ next: { pathname: '/apps' } })).toBe(true)
  })

  it('refuses removal while blocked but offers to disable', async () => {
    const actor = userEvent.setup()
    const sent = setup(
      planWith({
        code: 'scim_managed',
        fix_path: '/settings/users',
        removal_only: true,
      }),
    )
    expect(
      await screen.findByText(/A directory \(SCIM\) manages this account/),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'End access and remove' }),
    ).toBeDisabled()
    await actor.click(screen.getByRole('checkbox'))
    await actor.type(
      screen.getByLabelText('Type pat@example.com to confirm'),
      'pat@example.com',
    )
    await actor.click(
      screen.getByRole('button', { name: 'End access and disable' }),
    )
    await waitFor(() => {
      expect(sent).toEqual([{ plan_hash: 'h1', keep_user: true }])
    })
  })

  it('says how to undo keeping and never calls a pending mailbox done', async () => {
    const actor = userEvent.setup()
    setup(planWith(), {
      status: 200,
      body: {
        user_id: 'user_1',
        email: 'pat@example.com',
        outcome: 'disabled',
        steps: [{ step: 'mailboxes', status: 'pending', count: 0 }],
        pending_mailboxes: ['pat@example.test'],
      },
    })
    await actor.click(await screen.findByRole('checkbox'))
    expect(
      screen.getByText(/You can enable the account again/),
    ).toBeInTheDocument()
    await actor.type(
      screen.getByLabelText('Type pat@example.com to confirm'),
      'pat@example.com',
    )
    await actor.click(
      screen.getByRole('button', { name: 'End access and disable' }),
    )
    expect(
      await screen.findByText(/did not suspend pat@example\.test/),
    ).toBeInTheDocument()
    expect(screen.getByText('Not finished yet')).toBeInTheDocument()
    expect(screen.queryByText(/is disabled and has no access/)).toBeNull()
  })

  it('offers no way on for a sole team owner', async () => {
    setup(
      planWith({
        code: 'team_owner',
        resource_id: 'org_1',
        resource_name: 'Web',
        fix_path: '/settings/teams',
        removal_only: false,
      }),
    )
    expect(
      await screen.findByRole('link', { name: 'Open teams' }),
    ).toHaveAttribute('href', '/settings/teams')
    expect(screen.queryByRole('checkbox')).not.toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'End access and remove' }),
    ).toBeDisabled()
  })

  it('asks for another look when the plan changed', async () => {
    const actor = userEvent.setup()
    setup(planWith(), {
      status: 409,
      body: { error: 'the plan changed', code: 'plan_changed' },
    })
    await actor.type(
      await screen.findByLabelText('Type pat@example.com to confirm'),
      'pat@example.com',
    )
    await actor.click(
      screen.getByRole('button', { name: 'End access and remove' }),
    )
    expect(
      await screen.findByText(/Something changed since you opened this/),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Check again' }),
    ).toBeInTheDocument()
  })
})
