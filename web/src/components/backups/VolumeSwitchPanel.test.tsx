import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import {
  mountableLogicalName,
  mountableVolumeName,
} from '../../lib/volumeSwitch'
import { VolumeSwitchPanel } from './VolumeSwitchPanel'

interface Volume {
  name: string
  container_path: string
}

const RESTORED = 'app-web-data-r1a2b3c'

interface ServerOptions {
  restoredOnNode?: string
  app?: Record<string, unknown>
  /** Status codes by "METHOD path"; a 5xx restart takes effect once but loses its answer. */
  status?: Record<string, number>
  outcome?: string
  /** Another client's volume edit, saved while the app restarts. */
  otherEdit?: Volume
  /** The same, saved while the old schedule is being paused. */
  editOnPause?: Volume
  pending?: boolean
  /** The old volume's schedule is paused already. */
  oldPaused?: boolean
  /** Fields of the app's own container. */
  container?: Record<string, unknown>
  /** The replaced container keeps running on its volume. */
  oldKeepsRunning?: boolean
  /** So does the release before that one. */
  olderKeepsRunning?: boolean
  /** Docker volumes no container mounts, when not simply all unused ones. */
  unused?: string[]
  /** The compose answer, when the app is not a plain one. */
  compose?: Record<string, unknown>
}

/** An app "web" whose volume "data" was restored into RESTORED; a restart makes its volumes live. */
function stubServer({
  restoredOnNode = '',
  app = {},
  status = {},
  outcome = 'healthy',
  otherEdit,
  editOnPause,
  pending = false,
  oldPaused = false,
  container = {},
  oldKeepsRunning = false,
  olderKeepsRunning = false,
  unused,
  compose,
}: ServerOptions = {}) {
  const state = {
    volumes: [{ name: 'data', container_path: '/data' }] as Volume[],
    live: [{ name: 'data', container_path: '/data' }] as Volume[],
    previous: [] as Volume[],
    unused,
    restarts: 0,
    writes: [] as string[],
    paused: { data: oldPaused } as Record<string, boolean>,
  }
  const paused = state.paused
  const running = (
    name: string,
    volumes: Volume[],
    extra: Record<string, unknown> = {},
  ) => ({
    name,
    state: 'running',
    unavailable: [],
    mounts: volumes.map((v) => ({
      source: `app-web-${v.name}`,
      target: v.container_path,
    })),
    ...extra,
  })
  const json = (body: unknown, code = 200) =>
    Promise.resolve(new Response(JSON.stringify(body), { status: code }))
  const restart = () => {
    state.restarts++
    if (otherEdit && state.restarts === 1) state.volumes.push(otherEdit)
    state.previous = state.live
    state.live = [...state.volumes]
  }
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const path = url.replace('/api/v1/apps/web', '')
      const call = `${init?.method ?? 'GET'} ${path}`
      if (init?.method) state.writes.push(call)
      const code = status[call]
      if (code) {
        if (code >= 500 && path === '/restart') {
          restart()
          status[call] = 0
        }
        return json({ error: 'refused by test' }, code)
      }
      if (path.endsWith('/clone-restores'))
        return json([
          { id: 'vcr_1', status: 'succeeded', new_volume_name: RESTORED },
        ])
      // The server's answer for a plain app: itself as the only service, no revision.
      if (path === '/compose')
        return json(
          compose ?? {
            app_id: 'web',
            phase: 'running',
            services: [{ key: 'web', name: 'web', ready: 'True' }],
          },
        )
      if (path.endsWith('/volumes/orphaned'))
        return json(
          (
            state.unused ??
            [RESTORED, 'app-web-data'].filter(
              (n) => !state.live.some((v) => `app-web-${v.name}` === n),
            )
          ).map((name) => ({ name, node_id: restoredOnNode })),
        )
      if (path === '/volumes') {
        const body = JSON.parse(init?.body as string) as { volumes: Volume[] }
        state.volumes = body.volumes
        return json(body)
      }
      // Never pending, as for an app without an applied snapshot.
      if (path === '/pending-changes')
        return json({ pending, changes: [], apply_action: 'restart' })
      if (path === '/status') return json({ conditions: [] })
      if (path === '/apply-pending') return json({}, 202)
      if (path === '/restart') {
        restart()
        return json({ name: 'web' })
      }
      if (path.startsWith('/deploys/'))
        return json({
          id: `d${String(state.restarts)}`,
          outcome,
          outcome_reason: 'health check failed',
        })
      if (path === '/containers')
        return json([
          running('web-new', state.live, container),
          ...(oldKeepsRunning && state.restarts > 0
            ? [
                running('web-old', state.previous),
                running('web-old-r1', state.previous),
              ]
            : []),
          ...(olderKeepsRunning && state.restarts > 0
            ? [running('web-older', state.previous)]
            : []),
        ])
      if (path.includes('/backup-schedule')) {
        const volume = path.split('/')[2] ?? ''
        if (path.endsWith('/pause')) {
          paused[volume] = true
          if (editOnPause) state.volumes.push(editOnPause)
        }
        if (path.endsWith('/resume')) paused[volume] = false
        return json({
          target_id: 't1',
          schedule: '0 3 * * *',
          paused: paused[volume],
        })
      }
      return json({
        name: 'web',
        node_is_local: true,
        volumes: state.volumes,
        ...app,
      })
    }),
  )
  return state
}

async function confirmSwitch() {
  const confirm = await screen.findByRole('button', {
    name: 'Use restored data',
  })
  expect(confirm).toBeDisabled()
  await userEvent.click(screen.getByRole('checkbox'))
  await userEvent.click(confirm)
}

function renderPanel() {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <VolumeSwitchPanel
        app="web"
        volume="data"
        restored={RESTORED}
        restoreId="vcr_1"
        onClose={() => undefined}
      />
    </QueryClientProvider>,
  )
}

describe('VolumeSwitchPanel', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('knows which restored names the app can mount', () => {
    expect(mountableLogicalName('web', 'clone-web-data-ab12')).toBeNull()
    expect(mountableLogicalName('web', RESTORED)).toBe('data-r1a2b3c')
    expect(mountableVolumeName('web', 'data-r1a2b3c')).toMatch(
      /^app-web-data-r[0-9a-f]{6}$/,
    )
  })

  it('switches to the restored volume and back again', async () => {
    const state = stubServer()
    renderPanel()
    await confirmSwitch()
    const back = await screen.findByRole('button', {
      name: 'Go back to the old volume',
    })
    expect(state.live).toEqual([
      { name: 'data-r1a2b3c', container_path: '/data' },
    ])
    expect(state.writes).toEqual([
      'POST /apply-pending',
      'POST /volumes/data/backup-schedule/pause',
      'PUT /volumes',
      'POST /restart',
      'PUT /volumes/data-r1a2b3c/backup-schedule',
      'POST /volumes/data-r1a2b3c/backup-schedule/resume',
    ])
    state.writes = []
    await userEvent.click(back)
    expect(await screen.findByText(/now runs on data\./)).toBeInTheDocument()
    expect(state.live).toEqual([{ name: 'data', container_path: '/data' }])
    // The old schedule is only resumed, never rewritten.
    expect(state.writes).toEqual([
      'POST /apply-pending',
      'POST /volumes/data-r1a2b3c/backup-schedule/pause',
      'PUT /volumes',
      'POST /restart',
      'POST /volumes/data/backup-schedule/resume',
    ])
  })

  it.each<[string, ServerOptions, string]>([
    [
      'a volume on another server',
      { restoredOnNode: 'node-2' },
      'was not found',
    ],
    ['a per-node app', { app: { workload: 'per-node' } }, 'several servers'],
    [
      'an app with a replica elsewhere',
      { app: { replica_nodes: ['', 'node-2'] } },
      'several servers',
    ],
    [
      'an app that runs to completion',
      { app: { health: { restart: 'no' } } },
      'runs to completion',
    ],
    [
      'an app with other saved changes',
      { pending: true },
      'saved changes that are not applied yet',
    ],
    ['a stopped app', { app: { suspended: true } }, 'is stopped'],
    [
      'a service of a compose stack',
      {
        compose: {
          app_id: 'web',
          phase: 'running',
          revision: 2,
          services: [{ key: 'web', name: 'web', ready: 'True' }],
        },
      },
      'belongs to a compose stack',
    ],
    [
      'an app whose stack cannot be read',
      { status: { 'GET /compose': 403 } },
      'may not read a stack',
    ],
  ])('refuses %s', async (_name, options, text) => {
    const state = stubServer(options)
    renderPanel()
    expect(await screen.findByRole('alert')).toHaveTextContent(text)
    expect(
      screen.queryByRole('button', { name: 'Use restored data' }),
    ).not.toBeInTheDocument()
    expect(state.writes).toEqual([])
  })

  it.each<[string, ServerOptions, string, number]>([
    [
      'the restart is refused',
      { status: { 'POST /restart': 423 } },
      'refused by test The app was set back to data.',
      0,
    ],
    [
      'the restart answer is lost',
      { status: { 'POST /restart': 500 } },
      'set back to data.',
      2,
    ],
    ['the app does not start', { outcome: 'failed' }, 'health check failed', 2],
    [
      'the old schedule cannot be resumed',
      {
        outcome: 'failed',
        status: { 'POST /volumes/data/backup-schedule/resume': 500 },
      },
      'backup schedule of data is still paused',
      2,
    ],
  ])(
    'puts the old volume back when %s',
    async (_name, options, text, restarts) => {
      const state = stubServer(options)
      renderPanel()
      await confirmSwitch()
      expect(await screen.findByRole('alert')).toHaveTextContent(text)
      const data = [{ name: 'data', container_path: '/data' }]
      expect(state.volumes).toEqual(data)
      expect(state.live).toEqual(data)
      expect(state.restarts).toBe(restarts)
      expect(state.writes).not.toContain(
        'PUT /volumes/data-r1a2b3c/backup-schedule',
      )
      expect(state.writes.at(-1)).toBe(
        'POST /volumes/data/backup-schedule/resume',
      )
    },
  )

  it('keeps a volume edit made while the switch fails', async () => {
    const uploads = { name: 'uploads', container_path: '/uploads' }
    const state = stubServer({ outcome: 'failed', otherEdit: uploads })
    renderPanel()
    await confirmSwitch()
    expect(await screen.findByRole('alert')).toHaveTextContent('set back to')
    expect(state.volumes).toEqual([
      { name: 'data', container_path: '/data' },
      uploads,
    ])
  })

  it('names the paused schedule when it was not copied', async () => {
    stubServer({
      status: { 'PUT /volumes/data-r1a2b3c/backup-schedule': 500 },
    })
    renderPanel()
    await confirmSwitch()
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'schedule of data is paused and was not fully copied to data-r1a2b3c',
    )
  })

  it('does not overwrite a volume edit made right before the write', async () => {
    const uploads = { name: 'uploads', container_path: '/uploads' }
    const state = stubServer({ editOnPause: uploads })
    renderPanel()
    await confirmSwitch()
    expect(await screen.findByRole('alert')).toHaveTextContent('changed since')
    expect(state.writes).not.toContain('PUT /volumes')
    expect(state.writes.at(-1)).toBe(
      'POST /volumes/data/backup-schedule/resume',
    )
  })

  it('says that backups stay paused when the old schedule was paused', async () => {
    const state = stubServer({ oldPaused: true })
    renderPanel()
    const note = /backups of data-r1a2b3c are paused too/
    expect(await screen.findByText(note)).toBeInTheDocument()
    await confirmSwitch()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Go back to the old volume' }),
    )
    expect(await screen.findByText(/now runs on data\./)).toBeInTheDocument()
    expect(state.writes).not.toContain(
      'POST /volumes/data/backup-schedule/resume',
    )
  })

  it('goes back by the schedule state at the switch, not at the plan', async () => {
    const state = stubServer()
    renderPanel()
    await screen.findByRole('button', { name: 'Use restored data' })
    state.paused.data = true
    await confirmSwitch()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Go back to the old volume' }),
    )
    expect(await screen.findByText(/now runs on data\./)).toBeInTheDocument()
    expect(state.writes).not.toContain(
      'POST /volumes/data/backup-schedule/resume',
    )
  })

  it('keeps the paused note after the switch', async () => {
    stubServer({ oldPaused: true })
    renderPanel()
    await confirmSwitch()
    await screen.findByText(/now runs on data-r1a2b3c/)
    expect(
      screen.getByText(/backups of data-r1a2b3c are paused too/),
    ).toBeInTheDocument()
  })

  it('warns instead of reporting success when the mounts are hidden', async () => {
    stubServer({ container: { unavailable: ['health'] } })
    renderPanel()
    await confirmSwitch()
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'could not show which volume',
    )
    expect(screen.queryByText(/now runs on/)).not.toBeInTheDocument()
  })

  it.each<[string, ServerOptions, boolean]>([
    ['the old container still serves', { oldKeepsRunning: true }, false],
    [
      'the hold is unchanged and three releases run',
      {
        oldKeepsRunning: true,
        olderKeepsRunning: true,
        app: { previous_release_held_until: '2999-01-01T00:00:00Z' },
      },
      false,
    ],
    [
      'the hold is unchanged and two releases run',
      {
        oldKeepsRunning: true,
        app: { previous_release_held_until: '2999-01-01T00:00:00Z' },
      },
      true,
    ],
    [
      'the new container is still starting',
      { container: { health: { status: 'starting' } } },
      false,
    ],
    [
      'the new container is healthy',
      { container: { health: { status: 'healthy' } } },
      true,
    ],
  ])('checks the rollout when %s', async (_name, options, success) => {
    stubServer(options)
    renderPanel()
    await confirmSwitch()
    await new Promise((resolve) => setTimeout(resolve, 200))
    expect(screen.queryAllByText(/now runs on/)).toHaveLength(success ? 1 : 0)
  })

  it('refuses to go back to a volume that is gone', async () => {
    const state = stubServer()
    renderPanel()
    await confirmSwitch()
    const back = await screen.findByRole('button', {
      name: 'Go back to the old volume',
    })
    state.unused = []
    state.writes = []
    await userEvent.click(back)
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'app-web-data was not found',
    )
    expect(state.writes).toEqual([])
  })

  it('goes back while a held container still mounts the old volume', async () => {
    const options: ServerOptions = {
      oldKeepsRunning: true,
      unused: [RESTORED],
      app: {},
    }
    const state = stubServer(options)
    const held = vi.fn(() =>
      state.restarts
        ? `2999-01-0${String(state.restarts)}T00:00:00Z`
        : undefined,
    )
    Object.defineProperty(options.app, 'previous_release_held_until', {
      enumerable: true,
      get: held,
    })
    renderPanel()
    await confirmSwitch()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Go back to the old volume' }),
    )
    expect(await screen.findByText(/now runs on data\./)).toBeInTheDocument()
  })
})
