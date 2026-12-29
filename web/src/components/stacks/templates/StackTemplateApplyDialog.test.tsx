import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { StackTemplateApplyDialog } from './StackTemplateApplyDialog'
import { jsonResponse, renderWithProviders } from '../stacksTestUtils'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: React.ReactNode }) => (
    <a href="#stacks">{children}</a>
  ),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('StackTemplateApplyDialog', () => {
  it('previews the plan then applies with its hash and yaml files only', async () => {
    const fn = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(
      (url) =>
        Promise.resolve(
          jsonResponse(
            url.endsWith('/plan')
              ? {
                  stack: 'shop',
                  plan: {
                    hash: 'h1',
                    changes: [{ kind: 'App', name: 'shop', action: 'create' }],
                  },
                }
              : { stack: 'shop' },
          ),
        ),
    )
    vi.stubGlobal('fetch', fn)
    renderWithProviders(
      <StackTemplateApplyDialog
        defaultName="shop"
        files={[
          { name: 'app.yaml', content: 'kind: App' },
          { name: 'README.md', content: 'x' },
        ]}
        secretNames={['TOKEN']}
      />,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Create stack' }))
    fireEvent.change(await screen.findByLabelText('Secret TOKEN'), {
      target: { value: 'v' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Preview plan' }))
    expect(await screen.findByText(/App\/shop/)).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Apply' }))
    await waitFor(() => {
      const call = fn.mock.calls.find((c) => c[0].endsWith('/apply'))
      expect(call?.[1]?.body).toBe(
        JSON.stringify({
          project: 'shop',
          files: [{ name: 'app.yaml', content: 'kind: App' }],
          secrets: { TOKEN: 'v' },
          expected_plan_hash: 'h1',
        }),
      )
    })
  })

  async function planQueued(job: object) {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          jsonResponse(
            url.endsWith('/plan')
              ? {
                  status: 'queued',
                  poll_url: '/api/v1/stacks/shop/plan-jobs/pj_1',
                }
              : job,
          ),
        ),
      ),
    )
    renderWithProviders(
      <StackTemplateApplyDialog
        defaultName="shop"
        files={[{ name: 'app.yaml', content: 'kind: App' }]}
        secretNames={[]}
      />,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Create stack' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Preview plan' }))
  }

  it('shows the changes of a finished plan job and enables apply', async () => {
    await planQueued({
      status: 'done',
      result: {
        plan: {
          hash: 'h2',
          changes: [{ kind: 'Database', name: 'main', action: 'create' }],
        },
      },
    })
    expect(await screen.findByText(/Database\/main/)).toBeTruthy()
    expect(
      screen.getByRole('button', { name: 'Apply' }).hasAttribute('disabled'),
    ).toBe(false)
  })

  it('shows why a plan job failed and offers to plan again', async () => {
    await planQueued({
      status: 'failed',
      code: 'plan_timeout',
      error: 'too slow',
    })
    expect(await screen.findByText(/plan_timeout\): too slow/)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Plan again' })).toBeTruthy()
  })
})
