import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { ModalShell, type ModalShellSize } from './modal-shell'
import commonEn from '../../locales/en/common.json'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['common'],
  defaultNS: 'common',
  resources: { en: { common: commonEn } },
  interpolation: { escapeValue: false },
})

function setup(size?: ModalShellSize, onOpenChange = vi.fn()) {
  render(
    <I18nextProvider i18n={i18n}>
      <ModalShell
        open
        onOpenChange={onOpenChange}
        size={size}
        title="Connect Scaleway"
        subtitle="Paste keys"
        aside={<p>aside</p>}
        footer={<button type="button">Save</button>}
        footerStatus="Stored encrypted"
      >
        <p>main</p>
      </ModalShell>
    </I18nextProvider>,
  )
  return onOpenChange
}

describe('ModalShell', () => {
  it('names the dialog by its title and renders slots', () => {
    setup()
    expect(
      screen.getByRole('dialog', { name: 'Connect Scaleway' }),
    ).toBeTruthy()
    expect(screen.getByText('aside')).toBeTruthy()
    expect(screen.getByText('Stored encrypted')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Save' })).toBeTruthy()
  })

  it.each([
    ['sm', 'max-w-md'],
    ['md', 'max-w-160'],
    ['lg', 'max-w-200'],
    ['xl', 'max-w-240'],
  ] as const)('applies the %s width', (size, cls) => {
    setup(size)
    expect(screen.getByRole('dialog').className).toContain(cls)
  })

  it('toggles expanded and restores', () => {
    setup()
    const dialog = screen.getByRole('dialog')
    fireEvent.click(screen.getByRole('button', { name: 'Expand' }))
    expect(dialog.hasAttribute('data-expanded')).toBe(true)
    fireEvent.click(screen.getByRole('button', { name: /shrink|restore/i }))
    expect(dialog.hasAttribute('data-expanded')).toBe(false)
  })

  it('closes from the close control', () => {
    const onOpenChange = setup()
    fireEvent.click(screen.getByRole('button', { name: 'Close' }))
    expect(onOpenChange).toHaveBeenCalledWith(false)
  })
})
