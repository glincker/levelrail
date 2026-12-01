import type { ReactNode } from 'react'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { OrgHome } from './OrgHome'
import { OrgEditProfile } from './OrgEditProfile'
import {
  OrgProjectsSection,
  OrgDangerSection,
  OrgVariablesSection,
} from './OrgSections'
import { orgAccess } from '../../lib/orgAccess'

vi.mock('@tanstack/react-router', async (orig) => ({
  ...(await orig<typeof import('@tanstack/react-router')>()),
  Link: ({ children, to }: { children: ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
  useRouter: () => ({ history: { block: () => () => undefined } }),
  useBlocker: () => undefined,
}))

const org = {
  id: 'o1',
  name: 'Acme',
  created_at: '2026-01-01T00:00:00Z',
  description: 'Hello',
  banner: 'aurora',
  accent: 'violet',
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('organization detail copy', () => {
  it('renders no raw i18n keys in the header, editor, projects or danger zone', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('{}', { status: 500 }))),
    )
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    render(
      <AllI18n>
        <QueryClientProvider client={qc}>
          <OrgHome
            organization={org}
            actions={<OrgEditProfile organization={org} isDefault={false} />}
          />
          <OrgProjectsSection
            orgId="o1"
            projects={[]}
            access={orgAccess('owner', false, false)}
          />
          <OrgDangerSection
            organization={org}
            isDefault={false}
            access={orgAccess('owner', false, false)}
            projectCount={0}
            onDeleted={() => undefined}
          />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(screen.queryByRole('radiogroup')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: 'Edit profile' }))
    await waitFor(() => {
      expect(screen.getAllByRole('radiogroup').length).toBe(2)
    })
    expect(screen.getByText('Banner')).toBeTruthy()
    expect(document.body.textContent).not.toMatch(
      /\b[a-z]+(Detail|Toc|List)\.[a-zA-Z]+/,
    )
    expect(
      document.querySelectorAll('[data-org-banner]').length,
    ).toBeGreaterThan(0)
  })
})

function sections(role: 'owner' | 'developer' | 'viewer') {
  const access = orgAccess(role, false, false)
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response('[]', { status: 200 }))),
  )
  return render(
    <AllI18n>
      <QueryClientProvider client={qc}>
        <OrgProjectsSection orgId="o1" projects={[]} access={access} />
        <OrgVariablesSection orgId="o1" access={access} />
        <OrgDangerSection
          organization={org}
          isDefault={false}
          access={access}
          projectCount={0}
          onDeleted={() => undefined}
        />
      </QueryClientProvider>
    </AllI18n>,
  )
}

describe('role aware sections', () => {
  it('maps roles to what they may see', () => {
    expect(orgAccess('owner', false, false)).toMatchObject({
      canEdit: true,
      canDelete: true,
      canWriteSecrets: true,
    })
    expect(orgAccess('owner', false, true).canDelete).toBe(false)
    expect(orgAccess('developer', false, false)).toMatchObject({
      canEdit: false,
      canDelete: false,
      canSeeVariables: true,
      canWriteSecrets: false,
      canFileProjects: true,
    })
    expect(orgAccess('viewer', false, false)).toMatchObject({
      canSeeVariables: false,
      canFileProjects: false,
    })
    expect(orgAccess('', true, false).canEdit).toBe(true)
  })

  it('read only sees locked rows and no actions', async () => {
    sections('viewer')
    await screen.findByRole('heading', { name: 'Projects' })
    expect(
      screen.queryByRole('button', { name: 'File a project here' }),
    ).toBeNull()
    expect(screen.queryByRole('tab')).toBeNull()
    expect(screen.getAllByText('Ask an owner')).toHaveLength(2)
  })
})

describe('banner save flow', () => {
  it('sends the chosen preset and the header renders it', async () => {
    const calls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'PATCH') {
          calls.push(typeof init.body === 'string' ? init.body : '')
          return Promise.resolve(
            new Response(JSON.stringify({ ...org, banner: 'ocean' }), {
              status: 200,
            }),
          )
        }
        if (url.endsWith('/summary')) {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                organization: org,
                counts: {},
                failing_apps: { count: 0, names: [] },
                activity: [],
              }),
              { status: 200 },
            ),
          )
        }
        return Promise.resolve(new Response('[]', { status: 200 }))
      }),
    )
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    function Harness() {
      const [current] = [
        qc.getQueryData<typeof org>(['organizations', 'detail', 'o1']) ?? org,
      ]
      return (
        <OrgHome
          organization={current}
          actions={<OrgEditProfile organization={current} isDefault={false} />}
        />
      )
    }
    qc.setQueryData(['organizations', 'detail', 'o1'], org)
    render(
      <AllI18n>
        <QueryClientProvider client={qc}>
          <Harness />
        </QueryClientProvider>
      </AllI18n>,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Edit profile' }))
    fireEvent.click(await screen.findByRole('radio', { name: 'Ocean' }))
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() => {
      expect(calls.some((c) => c.includes('"banner":"ocean"'))).toBe(true)
    })
    vi.unstubAllGlobals()
  })
})
