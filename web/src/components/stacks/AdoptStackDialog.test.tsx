import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AdoptStackDialog } from './AdoptStackDialog'
import '@/test/allI18n'

vi.mock('@tanstack/react-router', () => ({
  Link: () => <a href="/">stacks</a>,
}))

function stubFetch(action: string) {
  const fn = vi.fn((url: string, init?: RequestInit) => {
    const body = url.startsWith('/api/v1/export')
      ? { files: [{ name: 'app-web.yaml', kind: 'App', content: 'a: 1' }] }
      : url.endsWith('/plan')
        ? {
            plan: {
              hash: 'h1',
              changes: [{ kind: 'App', name: 'web', action }],
            },
          }
        : {}
    void init
    return Promise.resolve(new Response(JSON.stringify(body)))
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

function renderDialog() {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <AdoptStackDialog
        open
        onClose={vi.fn()}
        selection={{ apps: ['web'], databases: [] }}
        defaultProject="shop"
      />
    </QueryClientProvider>,
  )
}

async function preview() {
  const user = userEvent.setup()
  await user.type(screen.getByLabelText('Stack name'), 'shop')
  const button = screen.getByRole('button', { name: 'Preview plan' })
  await waitFor(() => {
    expect(button).toBeEnabled()
  })
  await user.click(button)
  return user
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AdoptStackDialog', () => {
  it('requires a confirm when the plan would change live resources', async () => {
    stubFetch('update')
    renderDialog()
    const user = await preview()
    const apply = screen.getByRole('button', { name: 'Apply' })
    await screen.findByRole('checkbox')
    expect(apply).toBeDisabled()
    await user.click(screen.getByRole('checkbox'))
    expect(apply).toBeEnabled()
  })

  it('applies an ownership only plan with adopt and the plan hash', async () => {
    const fetchMock = stubFetch('noop')
    renderDialog()
    const user = await preview()
    await screen.findByText(/only records ownership/)
    await user.click(screen.getByRole('button', { name: 'Apply' }))
    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([url]) => url.endsWith('/apply'))
      expect(JSON.parse(call?.[1]?.body as string)).toMatchObject({
        adopt: true,
        expected_plan_hash: 'h1',
      })
    })
  })

  it('waits for a queued cloud plan before apply', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        const body = url.startsWith('/api/v1/export')
          ? { files: [{ name: 'app-web.yaml', kind: 'App', content: 'a: 1' }] }
          : url.endsWith('/plan')
            ? { poll_url: '/api/v1/stacks/shop/plan-jobs/pj_1' }
            : { status: 'running' }
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    renderDialog()
    await preview()
    await screen.findByText(/Planning the cloud resources/)
    expect(screen.getByRole('button', { name: 'Apply' })).toBeDisabled()
  })
})
