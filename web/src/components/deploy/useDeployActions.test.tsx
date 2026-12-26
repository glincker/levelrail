import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, expect, it, vi } from 'vitest'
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
