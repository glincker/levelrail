import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ComposeEditDialog } from './ComposeEditDialog'
import { AllI18n } from '../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import composeEn from '../locales/en/compose.json'
import smartEn from '../locales/en/smartDeploy.json'

function json(body: unknown, status = 200): Response {
  return {
    ok: status < 300,
    status,
    headers: new Headers(),
    json: () => Promise.resolve(body),
  } as unknown as Response
}

describe('ComposeEditDialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('offers an override for a policy block and resends with it', async () => {
    const writes: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = input instanceof Request ? input.url : input.toString()
        if (url.includes('/revisions/')) {
          return Promise.resolve(
            json({ revision: 1, compose: 'services: {}', profiles: [] }),
          )
        }
        if (init?.method === 'POST' && url.includes('base_revision=')) {
          writes.push(url)
          return Promise.resolve(
            json(
              {
                error: 'blocked by policy',
                code: 'policy_violation',
                violations: [
                  { service: 'web', code: 'policy_x', message: 'No latest' },
                ],
              },
              422,
            ),
          )
        }
        return Promise.resolve(json({ errors: [], notices: [], services: [] }))
      }),
    )
    const user = userEvent.setup()
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <ComposeEditDialog appId="shop" currentRevision={1} services={[]} />
        </QueryClientProvider>
      </AllI18n>,
    )
    await user.click(
      screen.getByRole('button', { name: composeEn.edit.button }),
    )
    await user.type(
      await screen.findByLabelText(composeEn.edit.fileLabel),
      ' #x',
    )
    await user.click(
      screen.getByRole('button', { name: composeEn.edit.review }),
    )
    const deploy = screen.getByRole('button', { name: composeEn.edit.deploy })
    await waitFor(() => expect(deploy).toBeEnabled())
    await user.click(deploy)
    await user.click(
      await screen.findByRole('button', {
        name: smartEn.policyOverride.offer,
      }),
    )
    await user.type(
      screen.getByLabelText(smartEn.policyOverride.reason),
      'hotfix',
    )
    await user.click(
      screen.getByRole('button', { name: smartEn.policyOverride.confirm }),
    )
    await waitFor(() => {
      expect(writes).toHaveLength(2)
    })
    expect(writes[1]).toContain(
      'override_policy=true&override_policy_reason=hotfix&override_policy_codes=web%3Apolicy_x',
    )
  })
})
