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
})
