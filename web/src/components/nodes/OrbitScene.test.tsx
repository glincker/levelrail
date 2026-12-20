import { fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import nodesEn from '../../locales/en/nodes.json'
import { OrbitScene } from './OrbitScene'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['nodes'],
  defaultNS: 'nodes',
  resources: { en: { nodes: nodesEn } },
  interpolation: { escapeValue: false },
})

describe('OrbitScene', () => {
  it('exposes a named group and a button per rider', () => {
    render(<OrbitScene onPick={vi.fn()} />)
    expect(
      screen.getByRole('group', { name: nodesEn.empty.sceneLabel }),
    ).toBeTruthy()
    expect(screen.getAllByRole('button')).toHaveLength(13)
  })

  it('shows the Mac rider only when asked', () => {
    render(<OrbitScene onPick={vi.fn()} showMac />)
    expect(screen.getByRole('button', { name: 'Connect Apple' })).toBeTruthy()
  })

  it('reports the picked kind and brand', () => {
    const onPick = vi.fn()
    render(<OrbitScene onPick={onPick} />)
    fireEvent.click(screen.getByRole('button', { name: 'Connect Hetzner' }))
    expect(onPick).toHaveBeenCalledWith('cloud', 'hetzner')
  })

  it('keeps decorative motion layers hidden from assistive tech', () => {
    const { container } = render(<OrbitScene onPick={vi.fn()} />)
    const pulse = container.querySelector('.orbit-pulse')
    expect(pulse?.closest('svg')?.getAttribute('aria-hidden')).toBe('true')
  })
})
