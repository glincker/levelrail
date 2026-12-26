import {
  act,
  render,
  renderHook,
  screen,
  waitFor,
} from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { RouteAnnouncer } from './RouteAnnouncer'
import { setPageTitle } from './pageTitleStore'
import { useRunLiveFeedback } from '../../hooks/useRunLiveFeedback'
import { BrandContext } from '../../lib/brandContext'
import type { Brand } from '../../types/brand'

function announcer(name: string, pathname = '/a') {
  return (
    <BrandContext.Provider value={{ Name: name } as Brand}>
      <RouteAnnouncer pathname={pathname} />
    </BrandContext.Provider>
  )
}

// i18n is not initialised in unit tests, so t() returns the key.
describe('RouteAnnouncer', () => {
  afterEach(() => {
    act(() => setPageTitle(''))
    document.title = ''
  })

  it('announces a changed title but not the first one', () => {
    render(<RouteAnnouncer pathname="/a" />)
    act(() => setPageTitle('Apps'))
    expect(screen.getByRole('status').textContent).toBe('')
    act(() => setPageTitle('Projects'))
    expect(screen.getByRole('status').textContent).toBe('shell.routeAnnounced')
  })

  it('names the tab after the page and the brand', () => {
    document.title = 'Acme'
    const view = render(announcer('Acme'))
    act(() => setPageTitle('Apps'))
    expect(document.title).toBe('Apps - Acme')
    act(() => setPageTitle('Projects'))
    view.rerender(announcer('Acme', '/b'))
    expect(document.title).toBe('Projects - Acme')
    document.title = 'Globex'
    view.rerender(announcer('Globex', '/b'))
    expect(document.title).toBe('Projects - Globex')
    act(() => setPageTitle(''))
    expect(document.title).toBe('Globex')
  })

  it('leaves a more specific page title alone', () => {
    document.title = 'web - Logs - Acme'
    render(announcer('Acme'))
    act(() => setPageTitle('web'))
    expect(document.title).toBe('web - Logs - Acme')
  })

  it('keeps the run label across a title change and drops only the label', async () => {
    document.title = 'Acme'
    render(announcer('Acme'))
    const run = renderHook(() =>
      useRunLiveFeedback('running', {
        running: 'Running',
        failed: 'Failed',
        doneToast: 'done',
        failedToast: 'failed',
      }),
    )
    act(() => setPageTitle('Apps'))
    await waitFor(() => expect(document.title).toBe('Running Apps - Acme'))
    run.unmount()
    expect(document.title).toBe('Apps - Acme')
  })
})
