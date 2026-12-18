import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/canvas.json'
import type { DraftOp } from '../../lib/canvasDraft'
import { CanvasChangeBar } from './CanvasChangeBar'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['canvas'],
  defaultNS: 'canvas',
  resources: { en: { canvas: en } },
  interpolation: { escapeValue: false },
})

const ops: DraftOp[] = [{ id: 'a', type: 'remove-app', name: 'web' }]

describe('CanvasChangeBar', () => {
  it('shows before and after, and passes the note', async () => {
    const onNote = vi.fn()
    render(
      <I18nextProvider i18n={i18n}>
        <CanvasChangeBar
          ops={ops}
          canReview
          onRemoveOp={vi.fn()}
          onDiscard={vi.fn()}
          onReview={vi.fn()}
          note=""
          onNote={onNote}
        />
      </I18nextProvider>,
    )
    await userEvent.click(screen.getByRole('button', { name: 'Details' }))
    expect(screen.getByText('Running')).toBeTruthy()
    expect(screen.getByText('Removed')).toBeTruthy()
    await userEvent.type(screen.getByLabelText('Deploy note'), 'x')
    expect(onNote).toHaveBeenCalledWith('x')
    expect(screen.getByRole('button', { name: 'Review changes' })).toBeTruthy()
  })

  it('folds the details list on Escape and keeps focus on the toggle', async () => {
    render(
      <I18nextProvider i18n={i18n}>
        <CanvasChangeBar
          ops={ops}
          canReview
          onRemoveOp={vi.fn()}
          onDiscard={vi.fn()}
          onReview={vi.fn()}
        />
      </I18nextProvider>,
    )
    const toggle = screen.getByRole('button', { name: 'Details' })
    await userEvent.click(toggle)
    expect(screen.queryByText('Removed')).toBeTruthy()
    await userEvent.keyboard('{Escape}')
    expect(screen.queryByText('Removed')).toBeNull()
    expect(document.activeElement).toBe(toggle)
  })
})
