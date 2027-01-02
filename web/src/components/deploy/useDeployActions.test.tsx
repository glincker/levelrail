import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, expect, it, vi } from 'vitest'
import { toast } from '@/components/ui/toast'
import type { GitSourceResource } from '../../types/gitSource'
import { useDeployActions } from './useDeployActions'

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => vi.fn(),
  useRouter: () => undefined,
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

const violation = (code: string) => ({
  code,
  message: code,
  next_action: 'fix it',
})

function refusal(...codes: string[]) {
  return new Response(
    JSON.stringify({
      error: codes[0],
      code: 'policy_violation',
      violations: codes.map(violation),
    }),
    { status: 422, headers: { 'Content-Type': 'application/json' } },
  )
}

it('accepts exactly the violations it showed and shows a changed set', async () => {
  const bodies: Record<string, unknown>[] = []
  const answers = [refusal('a', 'b'), refusal('a', 'b', 'c')]
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) => {
      if (init?.method !== 'POST') return Promise.resolve(new Response('{}'))
      bodies.push(JSON.parse(init.body as string) as Record<string, unknown>)
      return Promise.resolve(answers.shift() ?? refusal('unexpected'))
    }),
  )
  const client = new QueryClient()
  const { result } = renderHook(
    () => useDeployActions({ appName: 'web', onDone: vi.fn() }),
    {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    },
  )
  act(() => {
    result.current.deployImage('nginx:latest')
  })
  await waitFor(() => {
    expect(result.current.policyBlock?.violations).toHaveLength(2)
  })
  act(() => {
    result.current.overridePolicy('hotfix')
  })
  await waitFor(() => {
    expect(result.current.policyBlock?.violations).toHaveLength(3)
  })
  expect(bodies[1]).toMatchObject({
    override_policy: true,
    override_policy_reason: 'hotfix',
    override_policy_codes: ['a', 'b'],
  })
})

it('sends the trimmed deploy message', async () => {
  const bodies: Record<string, unknown>[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) => {
      if (init?.method !== 'POST') return Promise.resolve(new Response('{}'))
      bodies.push(JSON.parse(init.body as string) as Record<string, unknown>)
      return Promise.resolve(refusal('a'))
    }),
  )
  const client = new QueryClient()
  const { result } = renderHook(
    () =>
      useDeployActions({
        appName: 'web',
        message: ' fix checkout ',
        onDone: vi.fn(),
      }),
    {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    },
  )
  act(() => {
    result.current.deployImage('nginx:latest')
  })
  await waitFor(() => {
    expect(bodies[0]).toMatchObject({ message: 'fix checkout' })
  })
})

it('shows the warning of a git deploy that waits for its server', async () => {
  const add = vi.spyOn(toast, 'add')
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        new Response(
          init?.method === 'POST'
            ? JSON.stringify({
                id: 'dep_9',
                status: 'held',
                warning: 'message not saved',
                waiting_for_node: {
                  node: 'worker-b',
                  expires_at: '2026-01-04T00:00:00Z',
                },
              })
            : '{}',
          { status: 202, headers: { 'Content-Type': 'application/json' } },
        ),
      ),
    ),
  )
  const onDone = vi.fn()
  const source = {
    repo_url: 'https://example.com/web.git',
    build_type: 'dockerfile',
  } as GitSourceResource
  const client = new QueryClient()
  const { result } = renderHook(
    () => useDeployActions({ appName: 'web', source, onDone }),
    {
      wrapper: ({ children }: { children: ReactNode }) => (
        <QueryClientProvider client={client}>{children}</QueryClientProvider>
      ),
    },
  )
  act(() => {
    result.current.deployCommit('abc1234')
  })
  await waitFor(() => {
    expect(onDone).toHaveBeenCalledOnce()
  })
  expect(add.mock.calls.map(([options]) => options)).toMatchObject([
    { title: 'message not saved', type: 'warning' },
    { title: 'waiting.title', type: 'info' },
  ])
})
