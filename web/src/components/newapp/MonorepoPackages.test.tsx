import { afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { NewAppI18n } from '../../test/newAppI18n'
import { jsonResponse, nextAnalysis } from '../../test/newAppFixtures'
import { MonorepoPackages } from './MonorepoPackages'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))

afterEach(() => {
  vi.restoreAllMocks()
})

describe('MonorepoPackages required variables', () => {
  it('creates nothing until the values are typed, then sends them as secrets', async () => {
    const user = userEvent.setup()
    const calls: { url: string; body: string }[] = []
    vi.spyOn(globalThis, 'fetch').mockImplementation((input, init) => {
      const url =
        typeof input === 'string'
          ? input
          : input instanceof URL
            ? input.href
            : input.url
      calls.push({
        url,
        body: typeof init?.body === 'string' ? init.body : '',
      })
      if (url.endsWith('/imports/analyze')) {
        return Promise.resolve(jsonResponse({ ...nextAnalysis, databases: [] }))
      }
      if (url.endsWith('/builds')) {
        return Promise.resolve(jsonResponse({ id: 'att1' }))
      }
      return Promise.resolve(jsonResponse({}))
    })
    render(
      <QueryClientProvider client={new QueryClient()}>
        <NewAppI18n>
          <MonorepoPackages
            packages={[
              {
                name: 'web',
                dir: 'apps/web',
                tool: 'pnpm-workspace',
                depends_on: [],
                watch_paths: [],
              },
            ]}
            source={{
              provider: 'manual',
              repoUrl: 'https://github.com/acme/mono.git',
              branch: 'main',
            }}
            onPick={() => undefined}
          />
        </NewAppI18n>
      </QueryClientProvider>,
    )
    await user.click(screen.getByRole('checkbox'))
    await user.click(screen.getByRole('button', { name: /Create an app for/ }))

    const secret = await screen.findByLabelText('NEXTAUTH_SECRET')
    expect(secret).toHaveAttribute('type', 'password')
    expect(screen.getByRole('button', { name: 'Create web' })).toBeDisabled()
    expect(calls.map((c) => c.url)).toEqual(['/api/v1/imports/analyze'])

    for (const key of ['DATABASE_URL', 'NEXTAUTH_SECRET']) {
      const field = screen.queryByLabelText(key)
      if (field) await user.type(field, 'typed-value')
    }
    await user.click(screen.getByRole('button', { name: 'Create web' }))

    await waitFor(() => {
      expect(calls.some((c) => c.url.endsWith('/builds'))).toBe(true)
    })
    const created = calls.find((c) => c.url === '/api/v1/apps')
    expect(JSON.parse(created?.body ?? '{}')).toMatchObject({
      secret_env: expect.arrayContaining(['NEXTAUTH_SECRET']) as string[],
    })
    expect(
      calls.filter((c) => c.url.endsWith('/imports/analyze')),
    ).toHaveLength(1)
  })
})
