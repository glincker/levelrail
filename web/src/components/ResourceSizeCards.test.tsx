import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AllI18n } from '../test/allI18n'
import { ResourceSizeCards } from './ResourceSizeCards'

const noLimits = {
  memoryEnabled: false,
  memoryMib: '',
  cpuEnabled: false,
  cpuCores: '',
}

function renderCards(response: Response, onPick = vi.fn()) {
  vi.stubGlobal('fetch', vi.fn().mockResolvedValue(response))
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <AllI18n>
        <ResourceSizeCards values={noLimits} onPick={onPick} />
      </AllI18n>
    </QueryClientProvider>,
  )
  return onPick
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('ResourceSizeCards', () => {
  it('shows every preset the server lists, with its own sizes', async () => {
    const presets = [
      { name: 'small', cpu: 0.5, memory_bytes: 536_870_912 },
      { name: 'xlarge', cpu: 4, memory_bytes: 4_294_967_296 },
      { name: 'batch', cpu: 2, memory_bytes: 2_147_483_648 },
    ]
    const onPick = renderCards(
      new Response(JSON.stringify({ presets }), { status: 200 }),
    )

    await userEvent.click(await screen.findByRole('radio', { name: /batch/ }))

    expect(onPick).toHaveBeenCalledWith({
      id: 'batch',
      memoryMiB: 2048,
      cpus: 2,
    })
    expect(screen.getByRole('radio', { name: /Extra large/ })).toBeTruthy()
    expect(screen.queryByRole('radio', { name: /Medium/ })).toBeNull()
    expect(screen.queryByRole('status')).toBeNull()
  })

  it('falls back to the built-in three and says so', async () => {
    renderCards(new Response('{}', { status: 500 }))

    expect(await screen.findByRole('status')).toHaveTextContent(/built-in/)
    expect(screen.getAllByRole('radio')).toHaveLength(4)
    expect(screen.getByRole('radio', { name: /Medium/ })).toBeTruthy()
  })
})
