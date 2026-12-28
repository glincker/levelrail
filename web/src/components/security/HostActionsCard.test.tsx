import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import '../../i18n'
import {
  hostActionKeys,
  type HostActionsStatus,
} from '../../queries/hostActions'
import { HostActionsCard } from './HostActionsCard'

function show(data: HostActionsStatus) {
  const client = new QueryClient({
    defaultOptions: { queries: { staleTime: Infinity, retry: false } },
  })
  client.setQueryData(hostActionKeys.status, data)
  render(
    <QueryClientProvider client={client}>
      <HostActionsCard />
    </QueryClientProvider>,
  )
}

const base = {
  ssh: { applied: false, pending_confirm: false },
  docker: { config: '', can_revert: false },
}

describe('HostActionsCard', () => {
  it('offers no action when the server cannot be changed', async () => {
    show({ ...base, available: false, reason: 'in a container' })
    expect(await screen.findByText(/in a container/)).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Restart server' })).toBeNull()
  })

  it('asks to keep or undo a pending SSH change', async () => {
    show({
      ...base,
      available: true,
      ssh: { applied: true, pending_confirm: true },
    })
    expect(
      await screen.findByRole('button', { name: 'Keep the change' }),
    ).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Undo' })).toBeTruthy()
  })

  it('asks for the typed word before undoing a kept SSH change', async () => {
    show({
      ...base,
      available: true,
      ssh: { applied: true, pending_confirm: false },
    })
    fireEvent.click(await screen.findByRole('button', { name: 'Undo' }))
    expect(await screen.findByText(/REVERT/)).toBeTruthy()
  })
})
