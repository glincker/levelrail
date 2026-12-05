import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { NewSurfacesProviders } from '../../test/NewSurfacesProviders'
import { jsonResponse } from '../../test/newSurfacesI18n'
import { DatabaseSleepCard } from './DatabaseSleepCard'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

function renderCard(body: object) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(jsonResponse(body))),
  )
  render(
    <NewSurfacesProviders>
      <DatabaseSleepCard name="main" />
    </NewSurfacesProviders>,
  )
}

const base = {
  name: 'main',
  sleeping: false,
  stopped: false,
  eligible: true,
  blockers: [],
}

describe('DatabaseSleepCard', () => {
  it('lists blockers and keeps sleep disabled', async () => {
    renderCard({
      ...base,
      eligible: false,
      blockers: [
        { code: 'linked_apps_running', detail: '1 you cannot view' },
        { code: 'protected_environment', detail: 'environment prod' },
      ],
    })
    expect(await screen.findByText('1 you cannot view')).toBeInTheDocument()
    expect(
      screen.getByText('It is in a protected environment.'),
    ).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Put to sleep' })).toBeDisabled()
  })

  it('confirms before sleeping and warns about refused connections', async () => {
    renderCard(base)
    fireEvent.click(await screen.findByRole('button', { name: 'Put to sleep' }))
    expect(
      await screen.findByText(
        'Clients get connection refused while it is asleep.',
      ),
    ).toBeInTheDocument()
  })

  it('offers wake while asleep', async () => {
    renderCard({ ...base, sleeping: true, eligible: false })
    expect(
      await screen.findByRole('button', { name: 'Wake' }),
    ).toBeInTheDocument()
  })
})
