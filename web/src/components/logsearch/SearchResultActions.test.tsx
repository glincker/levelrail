import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { SearchResultActions } from './SearchResultActions'
import type { AllLogEntry } from '../../queries/logSearchAll'

const params = {
  q: '',
  level: '',
  sources: ['app'],
  fromIso: '2026-01-01T00:00:00Z',
  toIso: '2026-01-01T01:00:00Z',
}

const entry: AllLogEntry = {
  app: 'web',
  source: 'app',
  timestamp: '2026-01-01T00:00:00Z',
  stream: 'stdout',
  message: 'boom',
  level: 'error',
  structured: false,
}

function renderActions(q: string) {
  renderWithQueryI18n(
    <SearchResultActions params={{ ...params, q }} entries={[entry]} />,
  )
}

describe('SearchResultActions', () => {
  it('blocks the alert until the search has a phrase or level', () => {
    renderActions('')
    expect(screen.getByRole('button', { name: 'Alert on this' })).toBeDisabled()
  })

  it('offers the apps in the results when creating an alert', async () => {
    renderActions('boom')
    fireEvent.click(screen.getByRole('button', { name: 'Alert on this' }))
    expect(
      await screen.findByRole('checkbox', { name: 'web' }),
    ).toBeInTheDocument()
  })
})
