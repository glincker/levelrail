import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { LanguageSelect } from './LanguageSelect'
import { makeI18n, makeWrap } from './languageTestKit'

describe('LanguageSelect', () => {
  it('lists every language with its flag and marks the current one', async () => {
    const i18n = makeI18n('es')
    render(<LanguageSelect onChange={vi.fn()} />, { wrapper: makeWrap(i18n) })
    const select = screen.getByRole('combobox')
    expect(select).toHaveTextContent('Español')
    await userEvent.click(select)
    const options = await screen.findAllByRole('option')
    expect(options).toHaveLength(2)
    expect(options[0]).toHaveTextContent('English (US)')
    expect(options[1]).toHaveAttribute('aria-selected', 'true')
    for (const o of options) expect(o.querySelector('img')).not.toBeNull()
  })

  it('maps a regional language onto the supported code', () => {
    const i18n = makeI18n('es-MX')
    render(<LanguageSelect onChange={vi.fn()} />, { wrapper: makeWrap(i18n) })
    expect(screen.getByRole('combobox')).toHaveTextContent('Español')
  })

  it('reports the picked code', async () => {
    const onChange = vi.fn()
    render(<LanguageSelect onChange={onChange} />, {
      wrapper: makeWrap(makeI18n()),
    })
    await userEvent.click(screen.getByRole('combobox'))
    await userEvent.click(
      await screen.findByRole('option', { name: /Español/ }),
    )
    expect(onChange).toHaveBeenCalledWith('es')
  })

  it('offers the browser default only when asked', () => {
    render(<LanguageSelect value="" allowDefault onChange={vi.fn()} />, {
      wrapper: makeWrap(makeI18n()),
    })
    const select = screen.getByRole('combobox')
    expect(select).toHaveTextContent('Browser default')
    expect(select.querySelector('img')).not.toBeNull()
  })

  it('compact variant shows the code and an accessible name with the language', () => {
    render(<LanguageSelect variant="compact" onChange={vi.fn()} />, {
      wrapper: makeWrap(makeI18n('es')),
    })
    expect(screen.getByText('es')).toBeTruthy()
    expect(
      screen.getByRole('combobox', { name: /Cambiar idioma, actual: Español/ }),
    ).toBeTruthy()
  })
})
