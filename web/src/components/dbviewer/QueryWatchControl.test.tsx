import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import type { DbQueryWatch } from '../../types/databaseViewer'
import { QueryWatchControl } from './QueryWatchControl'

const save = vi.hoisted(() => vi.fn())

vi.mock('../../queries/databaseViewer', () => ({
  useWatchQuery: () => ({ mutate: save, isPending: false }),
  useUnwatchQuery: () => ({ mutate: vi.fn(), isPending: false }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { databases: {} } },
  ns: ['databases'],
  defaultNS: 'databases',
})

const saved: DbQueryWatch = {
  saved_query_id: 'sq_1',
  saved_query_name: 'orders',
  interval: '30m',
  condition: 'below',
  threshold: 0.5,
  enabled: true,
  state: 'ok',
}

function view(watch: DbQueryWatch | undefined) {
  return (
    <I18nextProvider i18n={testI18n}>
      <QueryWatchControl
        databaseName="shop"
        savedQueryId="sq_1"
        watch={watch}
      />
    </I18nextProvider>
  )
}

describe('QueryWatchControl', () => {
  it('fills the form from a watch that arrives after mount and accepts fractions', () => {
    const { rerender } = render(view(undefined))
    fireEvent.click(screen.getAllByRole('button')[0]!)
    rerender(view(saved))
    const inputs = screen.getAllByRole('textbox')
    expect(inputs[0]).toHaveValue('30m')
    const threshold = screen.getByRole('spinbutton')
    expect(threshold).toHaveValue(0.5)
    expect(threshold).toHaveAttribute('step', 'any')
  })

  it('keeps what the user typed when the watch refreshes', () => {
    const { rerender } = render(view(saved))
    fireEvent.click(screen.getAllByRole('button')[0]!)
    fireEvent.change(screen.getAllByRole('textbox')[0]!, {
      target: { value: '2h' },
    })
    rerender(view({ ...saved, interval: '45m', state: 'firing' }))
    expect(screen.getAllByRole('textbox')[0]!).toHaveValue('2h')
  })

  it('shows a field error for an empty threshold and saves nothing', () => {
    render(view(saved))
    fireEvent.click(screen.getAllByRole('button')[0]!)
    fireEvent.change(screen.getByRole('spinbutton'), {
      target: { value: '' },
    })
    fireEvent.click(
      screen.getByRole('button', { name: 'viewer.console.watch.save' }),
    )
    expect(screen.getByRole('alert')).toHaveTextContent(
      'viewer.console.watch.thresholdError',
    )
    expect(screen.getByRole('spinbutton')).toHaveAttribute(
      'aria-invalid',
      'true',
    )
    expect(save).not.toHaveBeenCalled()
  })
})
