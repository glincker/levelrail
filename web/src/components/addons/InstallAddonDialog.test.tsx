import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { resetAddonCache } from '../../i18n/addons'
import { InstallAddonDialog } from './InstallAddonDialog'

afterEach(() => {
  vi.unstubAllGlobals()
  resetAddonCache()
})

async function installFile(respond: () => Response) {
  const mock = vi.fn<(url: string, init?: RequestInit) => Promise<Response>>(
    (url) =>
      Promise.resolve(
        url.endsWith('/addons/install-file')
          ? respond()
          : new Response(JSON.stringify([])),
      ),
  )
  vi.stubGlobal('fetch', mock)
  const onClose = vi.fn()
  render(
    <AllI18n>
      <QueryClientProvider client={createTestQueryClient()}>
        <InstallAddonDialog onClose={onClose} />
      </QueryClientProvider>
    </AllI18n>,
  )
  const install = screen.getByRole('button', { name: 'Install' })
  expect(install).toBeDisabled()
  const file = new File(['{}'], 'nl.pack.json', { type: 'application/json' })
  await userEvent.upload(screen.getByLabelText('Signed .pack.json file'), file)
  await userEvent.click(install)
  return { mock, onClose, file }
}

describe('InstallAddonDialog', () => {
  it('sends the file untouched and closes on success', async () => {
    const { mock, onClose, file } = await installFile(() => new Response('{}'))
    await waitFor(() => {
      expect(onClose).toHaveBeenCalled()
    })
    const call = mock.mock.calls.find(([url]) =>
      url.endsWith('/addons/install-file'),
    )
    expect(call?.[1]?.method).toBe('POST')
    expect(call?.[1]?.body).toBe(file)
  })

  it('stays open and shows a refusal', async () => {
    const { onClose } = await installFile(
      () => new Response('{"error":"bad signature"}', { status: 422 }),
    )
    expect(await screen.findByRole('alert')).toHaveTextContent('bad signature')
    expect(onClose).not.toHaveBeenCalled()
  })
})
