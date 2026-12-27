import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AppExpiryCard } from './AppExpiryCard'
import { AppProcessesCard } from './AppProcessesCard'
import { OrphanReaperCard } from './OrphanReaperCard'
import { RollbackTargetsList } from './RollbackTargetsList'
import { jsonResponse } from '../test/newSurfacesI18n'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('failed card loads', () => {
  it.each([
    ['rollback targets', <RollbackTargetsList key="r" appName="web" />],
    ['app expiry', <AppExpiryCard key="e" appName="web" />],
    ['processes', <AppProcessesCard key="p" appName="web" />],
    ['orphans', <OrphanReaperCard key="o" />],
  ])('offers a retry when %s cannot be read', async (_, card) => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(jsonResponse({ error: 'store down' }, 500))),
    )
    renderWithQueryI18n(card)
    expect(
      await screen.findByRole('button', { name: 'Retry' }),
    ).toBeInTheDocument()
  })
})
