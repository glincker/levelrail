import { act, render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { RouteAnnouncer } from './RouteAnnouncer'
import { setPageTitle } from './pageTitleStore'

// i18n is not initialised in unit tests, so t() returns the key.
describe('RouteAnnouncer', () => {
  it('announces a changed title but not the first one', () => {
    render(<RouteAnnouncer pathname="/a" />)
    act(() => setPageTitle('Apps'))
    expect(screen.getByRole('status').textContent).toBe('')
    act(() => setPageTitle('Projects'))
    expect(screen.getByRole('status').textContent).toBe('shell.routeAnnounced')
  })
})
