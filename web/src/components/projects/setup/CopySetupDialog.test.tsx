import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { CopySetupDialog } from './CopySetupDialog'
import { renderSetup, setupServer, type SetupCall } from './testHarness'

vi.mock('@tanstack/react-router', () => ({
  useBlocker: () => ({ status: 'idle' }),
}))

describe('CopySetupDialog', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('names a raised limit, keeps protection on and writes after one confirmation', async () => {
    const calls: SetupCall[] = []
    vi.stubGlobal('fetch', vi.fn(setupServer(calls)))
    renderSetup(
      <CopySetupDialog fromId="from" toId="to" onClose={() => undefined} />,
    )

    await screen.findByText('Raises a limit')
    expect(screen.getByText('Kept as it is')).toBeTruthy()
    expect(calls.every((c) => c.method === 'GET')).toBe(true)

    await userEvent.click(
      screen.getByRole('button', { name: 'Change settings (1)' }),
    )
    await screen.findByText('Changed')

    const writes = calls.filter((c) => c.method !== 'GET')
    expect(writes.map((c) => `${c.method} ${c.url}`)).toEqual([
      'PUT /api/v1/projects/to/quota',
    ])
    expect(JSON.parse(writes[0]?.body ?? '{}')).toMatchObject({ max_apps: 10 })
  })
})
