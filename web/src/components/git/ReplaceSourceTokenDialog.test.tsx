import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { ReplaceSourceTokenDialog } from './ReplaceSourceTokenDialog'

it('sends only the new token and keeps the other source settings', async () => {
  const fetchMock = vi
    .fn()
    .mockResolvedValue(new Response('{}', { status: 200 }))
  vi.stubGlobal('fetch', fetchMock)
  const onClose = vi.fn()
  const user = userEvent.setup()
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <ReplaceSourceTokenDialog app="web" onClose={onClose} />
      </QueryClientProvider>
    </AllI18n>,
  )

  await user.type(screen.getByLabelText('Access token'), ' tok_new ')
  await user.click(screen.getByRole('button', { name: 'Save token' }))

  await waitFor(() => {
    expect(onClose).toHaveBeenCalled()
  })
  const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
  expect(url).toBe('/api/v1/apps/web/git-source?keep_unset=true')
  expect(init.body).toBe('{"token":"tok_new"}')
  vi.unstubAllGlobals()
})
