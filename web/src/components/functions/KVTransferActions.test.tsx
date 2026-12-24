import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { NewSurfacesProviders } from '../../test/NewSurfacesProviders'
import { jsonResponse } from '../../test/newSurfacesI18n'
import { saveBlobAs } from '../../lib/visitorsExport'
import { KVTransferActions } from './KVTransferActions'

vi.mock('../../lib/visitorsExport', () => ({ saveBlobAs: vi.fn() }))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('KVTransferActions', () => {
  it('downloads nothing when the dialog closes during an export', async () => {
    let answer: (r: Response) => void = () => {}
    const fetchMock = vi.fn((url: string) => {
      if (url.includes('/value?key=')) {
        return new Promise<Response>((resolve) => {
          answer = resolve
        })
      }
      return Promise.resolve(
        jsonResponse({ enabled: true, count: 1, keys: [{ key: 'a' }] }),
      )
    })
    vi.stubGlobal('fetch', fetchMock)
    render(
      <NewSurfacesProviders>
        <KVTransferActions name="hello" prefix="" enabled />
      </NewSurfacesProviders>,
    )
    await userEvent.click(screen.getByRole('button', { name: 'Export' }))
    await userEvent.click(screen.getByRole('button', { name: 'Download file' }))
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2))
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    answer(jsonResponse({ key: 'a', value: 'v', size: 1 }))
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(saveBlobAs).not.toHaveBeenCalled()
  })
})
