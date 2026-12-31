import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import observabilityEn from '../locales/en/observability.json'
import commonEn from '../locales/en/common.json'
import uiSharedEn from '../locales/en/uiShared.json'
import { LogTerminal } from './LogTerminal'
import type { LogLine } from '../hooks/useLogStream'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['uiShared', 'observability', 'common'],
  defaultNS: 'uiShared',
  resources: {
    en: {
      uiShared: uiSharedEn,
      observability: observabilityEn,
      common: commonEn,
    },
  },
  interpolation: { escapeValue: false },
})

// Scroll-position behavior (auto-scroll-to-bottom, pausing on manual
// scroll, isFinished stopping auto-scroll) is deliberately not covered
// here: jsdom has no layout engine, so scrollHeight/clientHeight/scrollTop
// are always 0 and any assertion about them would just be testing the
// mock, not real scroll behavior. The fullscreen toggle below is a real
// DOM/interaction change (a dialog mounts and unmounts) that jsdom can
// verify honestly.

const lines: LogLine[] = [
  { id: 1, line: 'starting build', stream: 'stdout' },
  { id: 2, line: 'build failed', stream: 'stderr' },
]

function renderTerminal() {
  const pause = vi.fn()
  const resume = vi.fn()
  render(
    <LogTerminal
      lines={lines}
      isPaused={false}
      pause={pause}
      resume={resume}
    />,
  )
  return { pause, resume }
}

describe('LogTerminal level chips', () => {
  afterEach(() => {
    cleanup()
  })

  it('Errors chip keeps the stderr behavior and All restores everything', async () => {
    const user = userEvent.setup()
    renderTerminal()

    await user.click(screen.getByRole('radio', { name: 'Errors' }))
    expect(screen.getByText('1 of 2 lines')).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: 'Errors' })).toBeChecked()

    await user.click(screen.getByRole('radio', { name: 'Warnings' }))
    expect(screen.getByText('0 of 2 lines')).toBeInTheDocument()

    await user.click(screen.getByRole('radio', { name: 'All' }))
    expect(screen.queryByText(/of 2 lines/)).not.toBeInTheDocument()
  })

  it('renders the jump to first error button', () => {
    renderTerminal()
    expect(
      screen.getByRole('button', { name: 'Jump to first error' }),
    ).toBeInTheDocument()
  })
})

describe('LogTerminal fullscreen toggle', () => {
  afterEach(() => {
    cleanup()
  })

  it('has no dialog mounted by default', () => {
    renderTerminal()
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('expands into a dialog and collapses back on toggle', async () => {
    const user = userEvent.setup()
    renderTerminal()

    await user.click(screen.getByRole('button', { name: 'View fullscreen' }))
    expect(await screen.findByRole('dialog')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Exit fullscreen' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('moves focus into the dialog on open and closes on Escape, returning focus to the trigger', async () => {
    const user = userEvent.setup()
    renderTerminal()

    const trigger = screen.getByRole('button', { name: 'View fullscreen' })
    await user.click(trigger)

    const dialog = await screen.findByRole('dialog')
    // Base UI queues initial focus via a microtask plus an animation
    // frame (FloatingFocusManager's enqueueFocus), not synchronously on
    // mount, so this has to poll rather than assert immediately.
    await waitFor(() => {
      expect(dialog).toContainElement(document.activeElement as HTMLElement)
    })

    await user.keyboard('{Escape}')
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    // Our own effect (LogTerminal.tsx) restores focus on the next tick
    // after the fullscreen -> non-fullscreen transition, not
    // synchronously, so this also has to poll.
    await waitFor(() => {
      expect(document.activeElement).toBe(
        screen.getByRole('button', { name: 'View fullscreen' }),
      )
    })
  })
})

describe('LogTerminal scrollTarget', () => {
  afterEach(() => {
    cleanup()
  })

  it('pauses follow mode once when asked to scroll to a line', () => {
    const pause = vi.fn()
    const resume = vi.fn()
    const target = { id: 1 }
    const { rerender } = render(
      <LogTerminal
        lines={lines}
        isPaused={false}
        pause={pause}
        resume={resume}
        scrollTarget={target}
      />,
    )
    expect(pause).toHaveBeenCalledTimes(1)
    rerender(
      <LogTerminal
        lines={lines}
        isPaused={true}
        pause={pause}
        resume={resume}
        scrollTarget={target}
      />,
    )
    expect(pause).toHaveBeenCalledTimes(1)
  })

  it('ignores a target that is not in the shown lines', () => {
    const pause = vi.fn()
    render(
      <LogTerminal
        lines={lines}
        isPaused={false}
        pause={pause}
        resume={vi.fn()}
        scrollTarget={{ id: 99 }}
      />,
    )
    expect(pause).not.toHaveBeenCalled()
  })
})
