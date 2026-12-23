import { act, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { ClipReveal } from './ClipReveal'
import commonEn from '../../locales/en/common.json'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['common'],
  defaultNS: 'common',
  resources: { en: { common: commonEn } },
  interpolation: { escapeValue: false },
})

const NAME = 'a-very-long-server-name-01'

function mockLayout(clipped: boolean) {
  vi.spyOn(HTMLElement.prototype, 'scrollWidth', 'get').mockReturnValue(
    clipped ? 200 : 50,
  )
  vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(100)
}

function ui() {
  return render(
    <I18nextProvider i18n={i18n}>
      <button type="button" className="truncate">
        <ClipReveal text={NAME} />
        {NAME}
      </button>
    </I18nextProvider>,
  )
}

afterEach(() => {
  vi.restoreAllMocks()
  vi.useRealTimers()
})

describe('ClipReveal', () => {
  it('shows on focus and hides on blur', async () => {
    mockLayout(true)
    ui()
    const btn = screen.getByRole('button')
    act(() => {
      btn.focus()
    })
    expect(await screen.findByRole('tooltip')).toHaveTextContent(NAME)
    act(() => {
      btn.blur()
    })
    expect(screen.queryByRole('tooltip')).toBeNull()
  })

  it('stays silent when the text is not clipped', () => {
    mockLayout(false)
    ui()
    act(() => {
      screen.getByRole('button').focus()
    })
    expect(screen.queryByRole('tooltip')).toBeNull()
  })

  it('opens a copy popover on long press', () => {
    vi.useFakeTimers()
    mockLayout(true)
    ui()
    const btn = screen.getByRole('button')
    fireEvent.pointerDown(btn, { pointerType: 'touch' })
    act(() => {
      vi.advanceTimersByTime(1000)
    })
    expect(screen.getByRole('button', { name: 'Copy' })).toBeTruthy()
  })

  it('does not nest an interactive element in the host', () => {
    mockLayout(true)
    ui()
    const btn = screen.getByRole('button')
    expect(btn.querySelector('a,button,input,[tabindex]')).toBeNull()
  })
})
