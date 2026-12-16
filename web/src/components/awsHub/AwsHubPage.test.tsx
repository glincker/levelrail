import type { ReactNode } from 'react'
import { cleanup, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { AwsHubPage } from './AwsHubPage'

vi.mock('@/components/shell/PageTemplate', () => ({
  PageTemplate: ({ children }: { children?: ReactNode }) => (
    <div>{children}</div>
  ),
}))
vi.mock('@/queries/cloudflareGrants', async (orig) => ({
  ...(await orig<typeof import('@/queries/cloudflareGrants')>()),
  useGrantsMe: () => ({ data: { root: true } }),
}))

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('AwsHubPage', () => {
  it('lists inventory rows once connected', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        await Promise.resolve()
        if (url.startsWith('/api/v1/aws/inventory'))
          return new Response(
            JSON.stringify({
              kind: 'instances',
              items: [
                {
                  provider: 'aws',
                  kind: 'instances',
                  id: 'i-1',
                  name: 'web-1',
                  status: 'running',
                  location: 'eu-west-1',
                  labels: {},
                  created_at: '',
                  attrs: { instance_type: 't3.micro' },
                },
              ],
              total: 1,
              limit: 25,
              offset: 0,
            }),
          )
        return new Response(
          JSON.stringify({
            connected: true,
            region: 'eu-west-1',
            check: {
              status: 'active',
              valid: true,
              readable_kinds: ['instances'],
              missing_kinds: [],
              counts: { instances: 1 },
              checked_at: '2026-01-01T00:00:00Z',
            },
            help: {
              token_url: 'https://console.aws.amazon.com/iam/',
              scope: 'ReadOnlyAccess',
            },
          }),
        )
      }),
    )
    renderWithQueryI18n(<AwsHubPage />)
    expect(await screen.findByText('web-1')).toBeTruthy()
    expect(screen.getByText('running')).toBeTruthy()
  })
})
