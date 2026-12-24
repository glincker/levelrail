import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import ReplaceExpiringSecretDialog from './ReplaceExpiringSecretDialog'
import { AllI18n } from '@/test/allI18n'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
  useRouter: () => null,
  useBlocker: () => undefined,
}))

const VALUE = 'sk_new_value_123'
const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status })

function fake({ locked = false, dateStatus = 204 } = {}) {
  const fetchMock = vi.fn((url: string, init?: RequestInit) => {
    if (init?.method === 'PUT') {
      const status = url.endsWith('/expiry') ? dateStatus : 204
      return Promise.resolve(
        status === 204
          ? new Response(null, { status })
          : json({ error: 'date refused' }, status),
      )
    }
    if (url.endsWith('/secrets')) {
      return Promise.resolve(
        json([{ key: 'PAY_KEY', locked, updated_at: 't1' }]),
      )
    }
    if (url.endsWith('/env/bound')) return Promise.resolve(json([]))
    if (url.endsWith('/pending-changes')) {
      return Promise.resolve(
        json({
          pending: true,
          apply_action: 'restart',
          changes: [{ kind: 'env', keys: ['OTHER'], since: 't' }],
        }),
      )
    }
    return Promise.resolve(
      json({ name: 'api', secret_env: ['PAY_KEY'], suspended: false }),
    )
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function open() {
  const client = new QueryClient()
  render(
    <AllI18n>
      <QueryClientProvider client={client}>
        <ReplaceExpiringSecretDialog
          appName="api"
          secretKey="PAY_KEY"
          onClose={() => undefined}
        />
      </QueryClientProvider>
    </AllI18n>,
  )
  return client
}

async function submit() {
  const user = userEvent.setup()
  await user.type(await screen.findByLabelText('New value for PAY_KEY'), VALUE)
  await user.click(screen.getByRole('checkbox', { name: 'Does not expire' }))
  await user.click(screen.getByRole('button', { name: 'Save' }))
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('ReplaceExpiringSecretDialog', () => {
  it('saves value and date, names waiting keys, keeps no value', async () => {
    fake()
    const client = open()
    await submit()
    expect(
      await screen.findByText('PAY_KEY was replaced and its expiry saved.'),
    ).toBeInTheDocument()
    expect(screen.getByText(/waiting changes: OTHER/)).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Restart api now' }),
    ).toBeInTheDocument()
    expect(document.body.innerHTML).not.toContain(VALUE)
    const cached = client
      .getQueryCache()
      .getAll()
      .map((q) => [q.queryKey, q.state.data])
    expect(JSON.stringify(cached)).not.toContain(VALUE)
  })

  it('stops before the restart when the list cannot be read again', async () => {
    const fetchMock = fake()
    open()
    await submit()
    const restart = await screen.findByRole('button', {
      name: 'Restart api now',
    })
    fetchMock.mockImplementationOnce(() =>
      Promise.reject(new TypeError('offline')),
    )
    await userEvent.click(restart)
    expect(
      await screen.findByText(/What is waiting has changed/),
    ).toBeInTheDocument()
    expect(fetchMock.mock.calls.some((c) => c[1]?.method === 'POST')).toBe(
      false,
    )
  })

  it('says the value is saved when the date is refused', async () => {
    fake({ dateStatus: 400 })
    open()
    await submit()
    expect(
      await screen.findByText(/the expiry date was refused/),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Set date again' }),
    ).toBeInTheDocument()
  })

  it('does not save a locked secret without the confirmation', async () => {
    const fetchMock = fake({ locked: true })
    open()
    await submit()
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
    expect(fetchMock.mock.calls.some((c) => c[1]?.method === 'PUT')).toBe(false)
  })
})
