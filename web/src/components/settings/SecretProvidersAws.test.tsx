import { afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import SecretProvidersSection from './SecretProvidersSection'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))
vi.mock('@/i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (key: string) => key,
}))

function parseBody(init: RequestInit): Record<string, unknown> {
  return typeof init.body === 'string'
    ? (JSON.parse(init.body) as Record<string, unknown>)
    : {}
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AWS Secrets Manager provider form', () => {
  it('sends one credential and never prefills the keys after save', async () => {
    const bodies: unknown[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method === 'PUT') {
          bodies.push(parseBody(init))
          return Promise.resolve(new Response('{}'))
        }
        return Promise.resolve(
          new Response(
            JSON.stringify({
              providers: [
                {
                  name: 'aws',
                  type: 'aws_secrets_manager',
                  project: '',
                  environment: '',
                  region: 'us-east-1',
                  self_hosted: false,
                  has_token: true,
                  updated_at: '2026-12-01T00:00:00Z',
                },
              ],
            }),
          ),
        )
      }),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SecretProvidersSection />
      </QueryClientProvider>,
    )
    const user = userEvent.setup()
    await user.click(await screen.findByRole('button', { name: /edit/i }))
    const keyId = screen.getByLabelText('aws.accessKeyId')
    const secret = screen.getByLabelText('aws.secretAccessKey')
    expect((keyId as HTMLInputElement).value).toBe('')
    expect((secret as HTMLInputElement).value).toBe('')
    await user.type(keyId, 'AKIAEXAMPLE')
    await user.type(secret, 'wJalrSECRET')
    await user.click(screen.getByRole('button', { name: /save/i }))
    await waitFor(() => {
      expect(bodies).toHaveLength(1)
    })
    expect(bodies[0]).toMatchObject({
      type: 'aws_secrets_manager',
      region: 'us-east-1',
      token: 'AKIAEXAMPLE:wJalrSECRET',
    })
    await user.click(await screen.findByRole('button', { name: /edit/i }))
    expect(
      screen.getByLabelText<HTMLInputElement>('aws.accessKeyId').value,
    ).toBe('')
    expect(
      screen.getByLabelText<HTMLInputElement>('aws.secretAccessKey').value,
    ).toBe('')
  })
})
