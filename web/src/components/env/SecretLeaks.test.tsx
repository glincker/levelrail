import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import {
  loadLeakPlan,
  replaceLeakedSecret,
  restartAndClose,
  type RunResult,
} from '../../lib/replaceLeakedSecret'
import { SecretLeaksSection } from './SecretLeaksSection'

vi.mock('../../hooks/useCanWriteSensitive', () => ({
  useCanWriteSensitive: () => true,
}))
vi.mock('../../hooks/useCanDeploy', () => ({ useCanDeploy: () => true }))
vi.mock('../../lib/replaceLeakedSecret', async (original) => ({
  ...(await original<typeof import('../../lib/replaceLeakedSecret')>()),
  loadLeakPlan: vi.fn(() =>
    Promise.resolve({
      plan: {
        findingId: 'sl_1',
        key: 'API_KEY',
        updatedAt: 't1',
        warnings: [{ reason: 'stack', source: 'prod' }],
      },
    }),
  ),
  replaceLeakedSecret: vi.fn(),
  restartAndClose: vi.fn(),
}))

const leak = {
  id: 'sl_1',
  app: 'web',
  kind: 'secret',
  name: 'API_KEY',
  count: 3,
  first_seen: '2026-01-01T00:00:00Z',
  last_seen: '2026-01-02T00:00:00Z',
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.clearAllMocks()
})

// Every app has one finding, with the same id on purpose.
function renderSection() {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      const app = url.split('/')[4]
      return Promise.resolve(new Response(JSON.stringify([{ ...leak, app }])))
    }),
  )
  const client = new QueryClient()
  const page = (appName: string) => (
    <QueryClientProvider client={client}>
      <SecretLeaksSection appName={appName} />
    </QueryClientProvider>
  )
  const { rerender } = render(page('web'))
  return {
    goTo: (appName: string) => {
      rerender(page(appName))
    },
  }
}

const openDialog = async () => {
  await userEvent.click(await screen.findByRole('button', { name: 'Replace' }))
  return screen.findByLabelText('New value of API_KEY')
}

describe('SecretLeaksSection', () => {
  it('lists a finding by name and dismisses it', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'POST'
          ? new Response(null, { status: 204 })
          : new Response(JSON.stringify([leak]), { status: 200 }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SecretLeaksSection appName="web" />
      </QueryClientProvider>,
    )
    expect(await screen.findByText('API_KEY')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Dismiss' }))
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/apps/web/secret-leaks/sl_1/dismiss',
      { method: 'POST' },
    )
  })

  it('forgets the typed value when the replace dialog closes', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify([leak])))),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SecretLeaksSection appName="web" />
      </QueryClientProvider>,
    )
    const open = await screen.findByRole('button', { name: 'Replace' })
    await userEvent.click(open)
    const field = await screen.findByLabelText('New value of API_KEY')
    expect(field).toHaveValue('')
    expect(field).toHaveAttribute('type', 'password')
    expect(field).toHaveAttribute('autocomplete', 'new-password')
    await userEvent.type(field, 'typed-then-dropped')
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    await userEvent.click(open)
    expect(await screen.findByLabelText('New value of API_KEY')).toHaveValue('')
  })

  it('warns before the value is entered', async () => {
    renderSection()
    await openDialog()
    expect(
      screen.getByText(/web is managed by the stack prod/),
    ).toBeInTheDocument()
  })

  it('never calls a restart after the same value a replacement', async () => {
    vi.mocked(replaceLeakedSecret).mockImplementation((_a, _p, _v, onStep) => {
      onStep('save', 'failed')
      return Promise.resolve({ outcome: 'same_value' })
    })
    vi.mocked(restartAndClose).mockResolvedValue({ outcome: 'closed' })
    renderSection()
    await userEvent.type(await openDialog(), 'same-value-for-test')
    await userEvent.click(
      screen.getByRole('button', { name: 'Save and restart' }),
    )
    const restart = await screen.findByRole('button', {
      name: 'Restart and close',
    })
    expect(restart).toBeDisabled()
    await userEvent.click(screen.getByRole('checkbox'))
    await userEvent.click(restart)
    expect(
      await screen.findByText(/did not change the value of API_KEY/),
    ).toBeInTheDocument()
    expect(screen.queryByText(/API_KEY replaced/)).not.toBeInTheDocument()
    expect(restartAndClose).toHaveBeenCalledOnce()
  })

  it('drops the open dialog and its value when the app changes', async () => {
    const { goTo } = renderSection()
    await userEvent.type(await openDialog(), 'typed-for-web')
    goTo('api')
    await waitFor(() => {
      expect(
        screen.queryByLabelText('New value of API_KEY'),
      ).not.toBeInTheDocument()
    })
    expect(await openDialog()).toHaveValue('')
    expect(loadLeakPlan).toHaveBeenLastCalledWith('api', 'sl_1')
  })

  it('blocks a second run while one is still going', async () => {
    let finish: (result: RunResult) => void = () => {}
    vi.mocked(replaceLeakedSecret).mockImplementation(
      () =>
        new Promise((resolve) => {
          finish = resolve
        }),
    )
    const { goTo } = renderSection()
    await userEvent.type(await openDialog(), 'value-for-test')
    await userEvent.click(
      screen.getByRole('button', { name: 'Save and restart' }),
    )
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(
      await screen.findByRole('button', { name: 'Replacing...' }),
    ).toBeDisabled()
    // Another app is free, and coming back still finds the run.
    goTo('api')
    expect(await screen.findByRole('button', { name: 'Replace' })).toBeEnabled()
    goTo('web')
    expect(
      await screen.findByRole('button', { name: 'Replacing...' }),
    ).toBeDisabled()
    act(() => {
      finish({ outcome: 'save_refused' })
    })
    expect(await screen.findByRole('button', { name: 'Replace' })).toBeEnabled()
  })
})
