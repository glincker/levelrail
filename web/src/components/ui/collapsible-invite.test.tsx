import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import commonEn from '../../locales/en/common.json'
import { CollapsibleInvite } from './collapsible-invite'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['common'],
  defaultNS: 'common',
  resources: { en: { common: commonEn } },
  interpolation: { escapeValue: false },
})

const KEY = 'test-invite'

function renderInvite(onClick = vi.fn()) {
  return render(
    <CollapsibleInvite
      logos={['linux', 'hetzner']}
      glyph={<span />}
      label="Connect more servers"
      primary={{ label: 'Add server', onClick }}
      storageKey={KEY}
    >
      <p>Panel body</p>
    </CollapsibleInvite>,
  )
}

describe('CollapsibleInvite', () => {
  beforeEach(() => window.localStorage.clear())
  afterEach(cleanup)

  it('starts expanded and minimizes into a pill that keeps the primary action', () => {
    const onClick = vi.fn()
    renderInvite(onClick)
    expect(screen.getByText('Panel body')).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: 'Minimize' }))
    expect(screen.getByText('Panel body')).not.toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: 'Add server' }))
    expect(onClick).toHaveBeenCalledOnce()
  })

  it('expands again from the pill and exposes aria-expanded', () => {
    renderInvite()
    fireEvent.click(screen.getByRole('button', { name: 'Minimize' }))
    const expand = screen.getByRole('button', { name: /Expand/ })
    expect(expand.getAttribute('aria-expanded')).toBe('false')
    fireEvent.click(expand)
    expect(screen.getByText('Panel body')).toBeVisible()
  })

  it('remembers the collapsed state', () => {
    const first = renderInvite()
    fireEvent.click(screen.getByRole('button', { name: 'Minimize' }))
    expect(window.localStorage.getItem(KEY)).toBe('1')
    first.unmount()
    renderInvite()
    expect(screen.getByText('Panel body')).not.toBeVisible()
  })
})
