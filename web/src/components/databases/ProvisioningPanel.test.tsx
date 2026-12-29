import { cleanup, render, screen } from '@testing-library/react'
import type { ProvisionFix } from '../../queries/databaseProvision'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ProvisioningView } from './ProvisioningPanel'
import type { ProvisionAttempt } from '../../queries/databaseProvision'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/x">{children}</a>
  ),
}))
vi.mock('@tanstack/react-query', () => ({ useQueryClient: () => ({}) }))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (k: string, o?: Record<string, string>) =>
      o?.step ? `${k} ${o.step}` : k,
  }),
}))

const STEPS = [
  'accepted',
  'docker_check',
  'pull_image',
  'create_volume',
  'credentials_and_tls',
  'create_container',
  'start',
  'wait_ready',
  'apply_settings',
  'ready',
]

function attempt(
  status: ProvisionAttempt['status'],
  over: Record<string, Partial<ProvisionAttempt['steps'][number]>>,
  failure?: ProvisionAttempt['failure'],
): ProvisionAttempt {
  return {
    attempt_id: 'prov_1',
    status,
    started_at: '2026-10-21T10:00:00Z',
    steps: STEPS.map((step) => ({ step, status: 'pending', ...over[step] })),
    events: [],
    failure,
  }
}

describe('ProvisioningView', () => {
  afterEach(cleanup)

  it('shows pending steps', () => {
    render(
      <ProvisioningView
        name="main"
        attempt={attempt('in_progress', { accepted: { status: 'done' } })}
        onFix={vi.fn()}
      />,
    )
    expect(screen.getAllByRole('listitem')).toHaveLength(STEPS.length)
    expect(screen.getByText('provision.title')).toBeTruthy()
  })

  it('shows the image pull percent', () => {
    render(
      <ProvisioningView
        name="main"
        attempt={attempt('in_progress', {
          pull_image: {
            status: 'started',
            current: 42,
            total: 100,
            detail: '2 of 5 layers',
          },
        })}
        onFix={vi.fn()}
      />,
    )
    expect(screen.getByText(/42%/)).toBeTruthy()
  })

  it('shows a failure and runs its fix', async () => {
    const onFix = vi.fn()
    render(
      <ProvisioningView
        name="main"
        attempt={attempt(
          'failed',
          { docker_check: { status: 'failed' } },
          {
            step: 'docker_check',
            reason: 'Docker is not responding',
            fix: { id: 'recheck_docker', label: 'Re-check Docker' },
          },
        )}
        onFix={onFix}
      />,
    )
    expect(screen.getByRole('alert').textContent).toContain(
      'Docker is not responding',
    )
    await userEvent.click(
      screen.getByRole('button', { name: 'Re-check Docker' }),
    )
    expect(onFix).toHaveBeenCalledWith('recheck_docker', false)
  })

  it('shows the ready state with next actions', () => {
    render(
      <ProvisioningView
        name="main"
        attempt={attempt('ready', { ready: { status: 'done' } })}
        onFix={vi.fn()}
      />,
    )
    expect(screen.getByText('provision.readyTitle')).toBeTruthy()
    expect(screen.getByText('provision.open')).toBeTruthy()
    expect(screen.getByText('provision.connectApp')).toBeTruthy()
  })

  it('counts done steps and names the current one', () => {
    render(
      <ProvisioningView
        name="main"
        attempt={attempt('in_progress', {
          accepted: { status: 'done' },
          docker_check: { status: 'done' },
          pull_image: { status: 'started' },
        })}
        onFix={vi.fn()}
      />,
    )
    const bar = screen.getByTestId('provision-progress')
    expect(bar.getAttribute('data-done')).toBe('2')
    expect(bar.getAttribute('data-total')).toBe('10')
    expect(
      screen.getByText(/provision.working/).getAttribute('aria-live'),
    ).toBe('polite')
    expect(
      screen
        .getByText('provision.steps.pull_image')
        .closest('li')
        ?.getAttribute('aria-current'),
    ).toBe('step')
  })

  it('collapses completed steps and expands them on click', async () => {
    render(
      <ProvisioningView
        name="main"
        attempt={attempt('in_progress', {
          accepted: { status: 'done' },
          docker_check: { status: 'done' },
          pull_image: { status: 'done' },
          create_volume: { status: 'done' },
          credentials_and_tls: { status: 'started' },
        })}
        onFix={vi.fn()}
      />,
    )
    expect(screen.getAllByRole('listitem')).toHaveLength(6)
    await userEvent.click(
      screen.getByRole('button', { name: 'provision.doneGroup' }),
    )
    expect(screen.getAllByRole('listitem')).toHaveLength(10)
  })

  it('says a raw Docker error at the Docker check in one sentence', () => {
    render(
      <ProvisioningView
        name="main"
        attempt={attempt('in_progress', {
          docker_check: {
            status: 'started',
            detail: 'Waiting for Docker: docker: docker: ping: refused',
          },
        })}
        onFix={vi.fn()}
      />,
    )
    expect(screen.getByText('provision.dockerNotResponding')).toBeTruthy()
    expect(screen.queryByText(/docker: docker:/)).toBeNull()
  })

  it('offers retry on a failure without fixes', async () => {
    const onFix = vi.fn()
    render(
      <ProvisioningView
        name="main"
        attempt={attempt(
          'failed',
          { create_container: { status: 'failed' } },
          { step: 'create_container', reason: 'boom' },
        )}
        onFix={onFix}
      />,
    )
    await userEvent.click(
      screen.getByRole('button', { name: 'provision.retry' }),
    )
    expect(onFix).toHaveBeenCalledWith('retry', false)
  })

  const crashed = (id: ProvisionFix['id'], label: string, confirm = false) =>
    attempt(
      'failed',
      { start: { status: 'failed' } },
      { step: 'start', reason: 'boom', fix: { id, label, confirm } },
    )

  it('raises memory through the settings form, not a bare retry', async () => {
    const onFix = vi.fn()
    render(
      <ProvisioningView
        name="main"
        attempt={crashed('raise_memory', 'Raise the memory limit')}
        stored={{ resources: { memory_bytes: 256 * 1024 * 1024 } }}
        onSaveSettings={vi.fn()}
        onFix={onFix}
      />,
    )
    await userEvent.click(
      screen.getByRole('button', { name: 'Raise the memory limit' }),
    )
    expect(screen.getByDisplayValue('512')).toBeTruthy()
    expect(onFix).not.toHaveBeenCalled()
  })

  it.each([
    'free_port',
    'review_config',
    'grant_capabilities',
    'reset_volume',
  ] as const)(
    'shows %s as advice with one plain retry',
    async (id) => {
      const onFix = vi.fn()
      render(
        <ProvisioningView
          name="main"
          attempt={crashed(id, 'Do the thing', id === 'reset_volume')}
          onFix={onFix}
        />,
      )
      expect(screen.getByText('Do the thing')).toBeTruthy()
      expect(screen.queryByRole('button', { name: 'Do the thing' })).toBeNull()
      await userEvent.click(
        screen.getByRole('button', { name: 'provision.retry' }),
      )
      expect(onFix).toHaveBeenCalledWith('retry', false)
    },
  )

  it('links free disk space to the storage page', () => {
    render(
      <ProvisioningView
        name="main"
        attempt={crashed('free_disk', 'Free up disk space')}
        onFix={vi.fn()}
      />,
    )
    expect(
      screen.getByRole('link', { name: 'Free up disk space' }),
    ).toBeTruthy()
  })
})
