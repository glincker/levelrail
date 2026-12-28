import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithProviders } from '../../../test/proxyTestUtils'
import { LogsTab } from './LogsTab'

vi.mock('../../../queries/deploys', () => ({
  useDeployStatus: () => ({ data: [] }),
}))
vi.mock('../../../queries/appHelpers', () => ({
  useAppHelpers: () => ({ data: undefined }),
}))

afterEach(() => vi.unstubAllGlobals())

describe('logs tab', () => {
  it('does not claim never deployed when the history fails to load', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(new Response('{}', { status: 500 })),
    )
    renderWithProviders(
      <LogsTab name="web" search={{}} onSearchChange={vi.fn()} />,
    )
    expect(
      await screen.findByRole('button', { name: /retry|try again/i }),
    ).toBeTruthy()
    expect(screen.queryByText(/neverDeployedTitle|No logs yet/)).toBeNull()
  })
})
