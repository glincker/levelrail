import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  act,
  cleanup,
  fireEvent,
  render,
  renderHook,
  screen,
} from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import { ZonePicker } from './ZonePicker'
import { ZoneFavicon } from './ZoneFavicon'
import { monogramLetter, monogramTint } from './zoneMonogram'
import { useZoneSelection } from './useZoneSelection'

const zones = [
  { id: 'a1', name: 'alpha.dev', status: 'active', favicon: false },
  { id: 'b2', name: 'beta.io', status: 'pending', favicon: false },
  { id: 'c3', name: 'gamma.org', status: 'active', favicon: false },
]

const wrap = (ui: React.ReactElement) => renderWithQueryI18n(ui)

afterEach(() => {
  cleanup()
  window.history.replaceState(null, '', '/')
  window.localStorage.clear()
  vi.unstubAllGlobals()
})

describe('ZonePicker', () => {
  it('filters live and shows the count', () => {
    wrap(<ZonePicker zones={zones} value="a1" onChange={() => {}} />)
    fireEvent.change(screen.getByRole('searchbox'), { target: { value: 'be' } })
    expect(screen.getAllByRole('option')).toHaveLength(1)
    expect(screen.getByText(/1 zone/)).toBeTruthy()
  })

  it('moves with the keyboard and selects on Enter', () => {
    const onChange = vi.fn()
    wrap(<ZonePicker allowAll zones={zones} value="" onChange={onChange} />)
    const list = screen.getByRole('listbox')
    fireEvent.keyDown(list, { key: 'ArrowDown' })
    fireEvent.keyDown(list, { key: 'ArrowDown' })
    fireEvent.keyDown(list, { key: 'Enter' })
    expect(onChange).toHaveBeenCalledWith('a1')
  })
})

describe('useZoneSelection', () => {
  it('reads the zone from the URL and writes changes back', () => {
    window.history.replaceState(null, '', '/?zone=b2')
    const { result } = renderHook(() =>
      useZoneSelection({ tab: 't', zoneIds: ['a1', 'b2'] }),
    )
    expect(result.current[0]).toBe('b2')
    act(() => result.current[1]('a1'))
    expect(result.current[0]).toBe('a1')
    expect(window.location.search).toBe('?zone=a1')
  })

  it('falls back to the first zone when the URL zone is unknown', () => {
    window.history.replaceState(null, '', '/?zone=zzz')
    const { result } = renderHook(() =>
      useZoneSelection({ tab: 't', zoneIds: ['a1', 'b2'] }),
    )
    expect(result.current[0]).toBe('a1')
  })
})

describe('ZoneFavicon', () => {
  it('shows a deterministic monogram and no image when favicon is false', () => {
    const { container } = render(
      <ZoneFavicon zoneId="a1" name="alpha.dev" favicon={false} />,
    )
    expect(container.querySelector('img')).toBeNull()
    expect(screen.getByTestId('zone-monogram').textContent).toBe('A')
    expect(monogramTint('alpha.dev')).toBe(monogramTint('alpha.dev'))
    expect(monogramLetter('')).toBe('?')
  })

  it('falls back to the monogram when the image errors', () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue({ ok: false, json: () => Promise.resolve({}) }),
    )
    const { container } = render(
      <ZoneFavicon zoneId="a1" name="alpha.dev" favicon />,
    )
    const img = container.querySelector('img')
    expect(img?.getAttribute('src')).toBe('/api/v1/cloudflare/zones/a1/favicon')
    fireEvent.error(img as HTMLImageElement)
    expect(container.querySelector('img')).toBeNull()
  })
})
