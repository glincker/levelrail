import { act, cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { reportError, resetConnectionForTests } from '../../lib/connectionStore'
import { StaleDataNotice } from './StaleDataNotice'

const loaded = { isError: false, data: [], dataUpdatedAt: Date.UTC(2026, 0, 2) }

function show(
  query: typeof loaded | (Omit<typeof loaded, 'data'> & { data: undefined }),
) {
  return render(
    <AllI18n>
      <StaleDataNotice queries={[query]} />
    </AllI18n>,
  )
}

// Offline pauses retries, so a query never reaches its error state.
function goOffline() {
  act(() => {
    reportError(new TypeError('Failed to fetch'))
    reportError(new TypeError('Failed to fetch'))
  })
}

describe('StaleDataNotice while the server is unreachable', () => {
  afterEach(() => {
    cleanup()
    resetConnectionForTests()
  })

  it('says how old the numbers are', () => {
    show(loaded)
    expect(screen.queryByRole('status')).toBeNull()
    goOffline()
    expect(screen.getByRole('status').textContent).toContain('2026')
  })

  it('stays quiet without data to date', () => {
    show({ ...loaded, data: undefined })
    goOffline()
    expect(screen.queryByRole('status')).toBeNull()
  })
})
