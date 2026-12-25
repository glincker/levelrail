import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { CancelRunButton } from './CancelRunButton'

function stubServer(status: number, body: unknown) {
  const fetchMock = vi.fn<typeof fetch>(() =>
    Promise.resolve(
      new Response(JSON.stringify(body), {
        status,
        headers: { 'Content-Type': 'application/json' },
      }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

async function confirm(action: string) {
  fireEvent.click(await screen.findByRole('button', { name: action }))
  const dialog = await screen.findByRole('dialog')
  fireEvent.click(within(dialog).getByRole('button', { name: action }))
  return dialog
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('CancelRunButton', () => {
  it.each([
    ['backup', 'Cancel backup', '/api/v1/backups/runs/r1/cancel'],
    ['restore', 'Cancel restore', '/api/v1/backups/restores/r1/cancel'],
    ['drill', 'Cancel drill', '/api/v1/backups/drills/r1/cancel'],
  ] as const)('stops a %s only after a confirm', async (kind, action, url) => {
    const fetchMock = stubServer(202, { id: 'r1', status: 'canceling' })
    renderWithQueryI18n(<CancelRunButton kind={kind} id="r1" />)
    await screen.findByRole('button', { name: action })
    expect(fetchMock).not.toHaveBeenCalled()
    await confirm(action)
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(url, { method: 'POST' })
    })
    const waiting = await screen.findByText('Canceling...')
    expect(waiting.closest('button')?.hasAttribute('disabled')).toBe(true)
  })

  it('keeps the dialog open and says why a cancel was refused', async () => {
    stubServer(409, { error: 'the restore is already replacing data' })
    renderWithQueryI18n(<CancelRunButton kind="restore" id="r1" />)
    const dialog = await confirm('Cancel restore')
    expect(
      await within(dialog).findByText('the restore is already replacing data'),
    ).toBeTruthy()
  })
})
