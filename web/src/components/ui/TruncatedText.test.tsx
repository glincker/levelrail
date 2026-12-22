import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { TruncatedText } from './TruncatedText'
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

function mockPointer(coarse: boolean) {
  window.matchMedia = vi.fn().mockImplementation((q: string) => ({
    matches: coarse && q.includes('coarse'),
    media: q,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  }))
}

function ui() {
  return render(
    <I18nextProvider i18n={i18n}>
      <TruncatedText text={NAME} />
    </I18nextProvider>,
  )
}

afterEach(() => {
  vi.restoreAllMocks()
})

describe('TruncatedText', () => {
  it('keeps the full text in the DOM for assistive tech', () => {
    mockLayout(true)
    mockPointer(false)
    ui()
    expect(screen.getByText(NAME)).toBeTruthy()
  })

  it('has no tab stop when the text fits', () => {
    mockLayout(false)
    mockPointer(false)
    ui()
    expect(screen.getByText(NAME).getAttribute('tabindex')).toBeNull()
  })

  it('is a tab stop with a tooltip on focus when clipped', async () => {
    mockLayout(true)
    mockPointer(false)
    ui()
    const el = screen.getByText(NAME)
    expect(el.getAttribute('tabindex')).toBe('0')
    el.focus()
    await waitFor(() => {
      expect(
        document.querySelector('[data-slot="tooltip-content"]'),
      ).not.toBeNull()
    })
  })

  it('opens a popover with Copy on tap with a coarse pointer', async () => {
    mockLayout(true)
    mockPointer(true)
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText },
      configurable: true,
    })
    ui()
    fireEvent.click(screen.getByText(NAME))
    fireEvent.click(await screen.findByRole('button', { name: 'Copy' }))
    expect(writeText).toHaveBeenCalledWith(NAME)
  })
})
