import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQuery } from '@/test/renderWithQuery'
import { StatusNotifyNote } from './StatusNotifyNote'

function stub(enabled: boolean, confirmed: number) {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) =>
      Promise.resolve(
        Response.json(
          (input as string).endsWith('/subscribers')
            ? { enabled: true, mail_ready: true, confirmed, subscribers: [] }
            : { enabled },
        ),
      ),
    ),
  )
}

describe('StatusNotifyNote', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('says how many subscribers are emailed', async () => {
    stub(true, 3)
    renderWithQuery(<StatusNotifyNote maintenance={false} mails />)
    expect(
      await screen.findByText('Confirmed subscribers who will be emailed: 3'),
    ).toBeInTheDocument()
  })

  it('says nothing is visible while the page is off', async () => {
    stub(false, 3)
    renderWithQuery(<StatusNotifyNote maintenance={false} mails />)
    expect(
      await screen.findByText(/^The status page is off/),
    ).toBeInTheDocument()
  })
})
