import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { GitPathFilterCheck } from './GitPathFilterCheck'
import { AllI18n } from '../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'

function renderCheck(dirty: boolean) {
  const bodies: unknown[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((_input: RequestInfo | URL, init?: RequestInit) => {
      bodies.push(JSON.parse(init?.body as string))
      return Promise.resolve({
        ok: true,
        status: 200,
        json: () =>
          Promise.resolve({
            app_deploys: false,
            reason: 'only ignored paths changed',
            packages: [],
          }),
      } as unknown as Response)
    }),
  )
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <GitPathFilterCheck appName="web" dirty={dirty} />
      </QueryClientProvider>
    </AllI18n>,
  )
  return bodies
}

describe('GitPathFilterCheck', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('sends the listed files and shows why a push would be skipped', async () => {
    const bodies = renderCheck(false)
    await userEvent.type(
      screen.getByLabelText('Check a change against these filters'),
      'docs/a.md{enter}',
    )
    await userEvent.click(screen.getByRole('button', { name: 'Check' }))
    expect(await screen.findByRole('status')).toHaveTextContent(
      'only ignored paths changed',
    )
    expect(bodies).toEqual([{ files: ['docs/a.md'] }])
  })

  it('waits for unsaved filters to be saved', async () => {
    renderCheck(true)
    await userEvent.type(
      screen.getByLabelText('Check a change against these filters'),
      'a',
    )
    expect(screen.getByRole('button', { name: 'Check' })).toBeDisabled()
  })
})
