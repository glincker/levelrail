import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { commandText } from '@/test/commandText'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { BrandContext } from '@/lib/brandContext'
import type { Brand } from '@/types/brand'
import type {
  SelfUpgradeAttempt,
  SelfUpgradeInstall,
  SelfUpgradePlan,
} from '@/queries/selfUpgrade'
import type { UpdateStatus, UpgradeCheck } from '@/queries/updates'
import { UpdateStatusHeader } from './UpdateStatusHeader'
import { readableError } from './upgradePoints'
import { pastVersions, shortVersion } from './versionHistory'

const brand: Brand = {
  Name: 'Acme',
  ShortName: 'acme',
  BinaryName: 'acme',
  Domain: 'example.test',
  SupportURL: '',
  PrimaryColor: 'black',
  LogoSVG: '',
  DocsURL: '',
  DiscussionsURL: '',
  RepoURL: '',
}

const status: UpdateStatus = {
  current_version: 'v1.0.0',
  latest_version: 'v1.1.0',
  update_available: true,
  release_url: 'https://example.test/notes',
  published_at: null,
}

const plan: SelfUpgradePlan = {
  current_version: 'v1.0.0',
  target_version: 'v1.1.0',
  breaking: [],
  notes_available: true,
  can_apply: true,
  command: 'sudo acme self-upgrade --to v1.1.0',
  steps: [],
}

const dockerDown: UpgradeCheck = {
  code: 'docker_engine',
  name: 'Docker Engine version',
  status: 'fail',
  message: 'Get "http://%2Fvar%2Frun%2Fdocker.sock/version": refused',
}

function setup(opts: {
  plan?: SelfUpgradePlan
  checks?: UpgradeCheck[]
  install?: SelfUpgradeInstall
}) {
  const posts: { url: string; body: string }[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const json = (body: unknown) =>
        Promise.resolve(
          new Response(JSON.stringify(body), {
            headers: { 'Content-Type': 'application/json' },
          }),
        )
      if (init?.method === 'POST') {
        posts.push({ url, body: init.body as string })
        return json({ status: 'started', target_version: 'v1.1.0' })
      }
      if (url.includes('/updates/preflight'))
        return json({
          ...status,
          release_notes: '',
          checks: opts.checks ?? [],
          blocked: (opts.checks ?? []).length > 0,
          upgrade_command: '',
          rollback_command: '',
        })
      if (url.includes('/self-upgrade/plan')) return json(opts.plan ?? plan)
      if (url.includes('/self-upgrade/attempts')) return json({ attempts: [] })
      if (url.includes('/self-upgrade/status'))
        return json({
          current_version: 'v1.0.0',
          running: null,
          last_finished: null,
          verified: true,
          install: opts.install,
        })
      if (url.includes('/updates/releases'))
        return json({ releases: [], retained_only: [] })
      if (url.endsWith('/updates/schedule'))
        return json({
          available: true,
          server_timezone: 'UTC',
          active: null,
          recent: [],
          next_window: null,
        })
      if (url.endsWith('/api/v1/users')) return json([])
      if (url.endsWith('/api/v1/updates')) return json(status)
      return Promise.resolve(new Response('{}', { status: 404 }))
    }),
  )
  renderWithQueryI18n(
    <BrandContext.Provider value={brand}>
      <UpdateStatusHeader initial={status} />
    </BrandContext.Provider>,
  )
  return posts
}

beforeEach(() => {
  window.localStorage.clear()
})
afterEach(() => {
  vi.unstubAllGlobals()
})

describe('UpdateStatusHeader', () => {
  it('starts the update from the hero after a confirm', async () => {
    const posts = setup({})
    const update = await screen.findByRole('button', { name: 'Update now' })
    await waitFor(() => {
      expect(update).toBeEnabled()
    })
    await userEvent.click(update)
    const dialog = await screen.findByRole('dialog')
    await userEvent.click(
      within(dialog).getByRole('button', { name: 'Upgrade now' }),
    )
    await waitFor(() => {
      expect(posts).toHaveLength(1)
    })
    expect(JSON.parse(posts[0]?.body ?? '{}')).toEqual({
      target: 'v1.1.0',
      ack: [],
    })
  })

  it('shows the Recovery block in the confirm step', async () => {
    setup({
      plan: {
        ...plan,
        backup: {
          will_take: true,
          restore_command: 'sudo acme restore pre-upgrade.tar',
        },
      },
    })
    const update = await screen.findByRole('button', { name: 'Update now' })
    await waitFor(() => {
      expect(update).toBeEnabled()
    })
    await userEvent.click(update)
    const dialog = await screen.findByRole('dialog')
    expect(
      within(dialog).getByText('If something goes wrong'),
    ).toBeInTheDocument()
  })

  it('lists every blocker once behind the chip, with one re-check', async () => {
    setup({
      plan: { ...plan, can_apply: false, cannot_apply_reason: 'not root' },
      install: { kind: 'service', blocker: 'not_root', reason: 'not root' },
      checks: [dockerDown],
    })
    await userEvent.click(
      await screen.findByRole('button', { name: '2 things to fix' }),
    )
    const dialog = await screen.findByRole('dialog')
    expect(
      within(dialog).getByText('The server is not running as root'),
    ).toBeInTheDocument()
    expect(
      within(dialog).getByText('Docker is not responding'),
    ).toBeInTheDocument()
    expect(
      within(dialog).getByText(
        commandText('sudo acme self-upgrade --to v1.1.0'),
      ),
    ).toBeInTheDocument()
    expect(
      within(dialog).getAllByRole('button', { name: 'Re-check' }),
    ).toHaveLength(1)
    expect(screen.queryByRole('button', { name: 'Update now' })).toBeNull()
  })
})

describe('version helpers', () => {
  it('shortens development builds only', () => {
    expect(shortVersion('v2.0.3-412-g12e6dda985')).toBe('v2.0.3 +412')
    expect(shortVersion('v2.0.3')).toBe('v2.0.3')
  })

  it('lists only real versions older than the running one', () => {
    const attempt = (from_version: string) =>
      ({ from_version, outcome: 'succeeded' }) as SelfUpgradeAttempt
    expect(
      pastVersions(
        undefined,
        [attempt('v1.9.0'), attempt('v1.10.0'), attempt('v3.0.0')],
        'v2.0.0',
      ).map((p) => p.version),
    ).toEqual(['v1.10.0', 'v1.9.0'])
  })

  it('decodes socket paths in errors and leaves plain percent signs', () => {
    expect(readableError('http://%2Fvar%2Frun/x at 90% full')).toBe(
      'http:///var/run/x at 90% full',
    )
  })
})
