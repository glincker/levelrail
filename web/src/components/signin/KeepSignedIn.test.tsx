import { act, render, renderHook, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { KeepSignedIn } from './KeepSignedIn'
import { writeRemember } from './rememberChoice'
import { useRememberCookie } from './useRememberCookie'
import '@/test/allI18n'

const ticked = () => document.cookie.includes('remember_session=1')

afterEach(() => {
  writeRemember(true)
  window.localStorage.clear()
  document.cookie = 'remember_session=; Path=/; Max-Age=0'
  vi.useRealTimers()
})

describe('KeepSignedIn', () => {
  it('is ticked by default and states both limits', () => {
    render(<KeepSignedIn days={30} idle="168h0m0s" />)
    expect(screen.getByRole('checkbox')).toBeChecked()
    expect(
      screen.getByText(/30 days, or 7 days without use.*shared computer/),
    ).toBeInTheDocument()
  })

  it('keeps an untick across a reload', async () => {
    const first = render(<KeepSignedIn days={30} />)
    await userEvent.click(screen.getByRole('checkbox'))
    first.unmount()
    render(<KeepSignedIn days={30} />)
    expect(screen.getByRole('checkbox')).not.toBeChecked()
    expect(ticked()).toBe(false)
  })

  it('shows nothing and writes no cookie when the server says 0', () => {
    const { container } = render(<KeepSignedIn days={0} />)
    renderHook(() => useRememberCookie(0))
    expect(container).toBeEmptyDOMElement()
    expect(ticked()).toBe(false)
  })

  it('still counts after 20 minutes on the page', () => {
    vi.useFakeTimers()
    renderHook(() => useRememberCookie(30))
    expect(ticked()).toBe(true)
    act(() => {
      vi.advanceTimersByTime(20 * 60_000)
    })
    expect(ticked()).toBe(true)
  })
})
