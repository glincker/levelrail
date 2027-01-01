import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { useOpenPort } from '../../queries/instabox'
import { PortList } from './PortList'

afterEach(() => vi.unstubAllGlobals())

const PORTS = '/api/v1/sandbox/accounts/a1/boxes/b1/ports'

// The list only holds ports opened in this tab, so open one first.
function Harness({ canWrite }: { canWrite: boolean }) {
  const open = useOpenPort('a1', 'b1')
  return (
    <>
      <button
        type="button"
        onClick={() => {
          open.mutate({ port: 3000, access: 'public' })
        }}
      >
        seed
      </button>
      <PortList account="a1" box="b1" canWrite={canWrite} />
    </>
  )
}

async function setup(canWrite: boolean, closeStatus = 204) {
  const calls: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string, init?: RequestInit) => {
      calls.push(`${init?.method ?? 'GET'} ${input}`)
      if (init?.method === 'POST') {
        const port = { url: 'https://x.example', access: 'public' }
        return Promise.resolve(new Response(JSON.stringify(port)))
      }
      return Promise.resolve(
        closeStatus === 204
          ? new Response(null, { status: 204 })
          : new Response(JSON.stringify({ error: 'provider down' }), {
              status: closeStatus,
            }),
      )
    }),
  )
  renderWithQueryI18n(<Harness canWrite={canWrite} />)
  await userEvent.click(screen.getByRole('button', { name: 'seed' }))
  const close = await screen.findByRole('button', { name: 'Close port 3000' })
  return { calls, close }
}

async function confirmClose(close: HTMLElement) {
  await userEvent.click(close)
  const dialog = await screen.findByRole('dialog')
  await userEvent.click(
    within(dialog).getByRole('button', { name: 'Close port' }),
  )
  return dialog
}

describe('PortList', () => {
  it('closes a port only after confirming and removes its row', async () => {
    const { calls, close } = await setup(true)
    await userEvent.click(close)
    expect(calls).not.toContain(`DELETE ${PORTS}/3000`)
    await userEvent.keyboard('{Escape}')
    await confirmClose(close)
    await waitFor(() => {
      expect(screen.queryByText('https://x.example')).not.toBeInTheDocument()
    })
    expect(calls).toContain(`DELETE ${PORTS}/3000`)
  })

  it('keeps the row and shows the error when closing fails', async () => {
    const { close } = await setup(true, 502)
    const dialog = await confirmClose(close)
    expect(await within(dialog).findByText('provider down')).toBeVisible()
    expect(screen.getByText('https://x.example')).toBeInTheDocument()
  })

  it('cannot close without write access', async () => {
    const { close } = await setup(false)
    expect(close).toBeDisabled()
  })
})
