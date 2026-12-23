import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { LockedOutDialog } from './LockedOutDialog'
import { shellQuote } from '../lib/cliCommand'
import { renderInRouter } from '@/test/renderInRouter'

vi.mock('../hooks/useBrand', () => ({
  useBrand: () => ({ BinaryName: 'srv' }),
}))

async function openDialog(username?: string, installKind = 'host') {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        Response.json({ local_vm: false, install_kind: installKind }),
      ),
    ),
  )
  await renderInRouter(<LockedOutDialog username={username} />)
  await userEvent.click(screen.getByRole('button'))
  await screen.findByRole('dialog')
  return Array.from(document.querySelectorAll('code'), (c) => c.textContent)
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('LockedOutDialog', () => {
  it('shows commands that run as written', async () => {
    const commands = await openDialog()
    expect(commands).toHaveLength(3)
    for (const command of commands) {
      expect(command).toMatch(/^sudo \/usr\/local\/bin\/srv /)
      expect(command).not.toMatch(/[<>]/)
    }
    expect(commands[0]).toContain('--username YOUR_USERNAME')
  })

  it('quotes the typed username', async () => {
    const commands = await openDialog("a'b")
    expect(commands[0]).toBe(
      "sudo /usr/local/bin/srv recover-admin --username 'a'\\''b'",
    )
    expect(shellQuote('$(id); x')).toBe("'$(id); x'")
  })

  it('runs through docker exec in a container install', async () => {
    const commands = await openDialog(undefined, 'container')
    for (const command of commands) {
      expect(command).toMatch(/^sudo docker exec CONTAINER_NAME \/app\/srv /)
    }
  })
})
