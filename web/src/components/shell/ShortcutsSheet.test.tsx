import * as React from 'react'
import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { ShortcutsSheet } from './ShortcutsSheet'
import { useShortcuts } from '@/hooks/useShortcuts'

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => vi.fn(),
  useRouter: () => ({ routesByPath: { '/domains': {} } }),
}))
vi.mock('@/hooks/useExperimental', () => ({
  useExperimentalFeatures: () => [],
}))

function Harness() {
  const [open, setOpen] = React.useState(false)
  useShortcuts({
    onOpenStageOverlay: () => undefined,
    onShowShortcuts: () => {
      setOpen(true)
    },
  })
  return (
    <>
      <input aria-label="name" />
      <ShortcutsSheet open={open} onOpenChange={setOpen} />
    </>
  )
}

describe('ShortcutsSheet', () => {
  it('opens on ? and lists the go-to chords for reachable routes', () => {
    render(<Harness />)
    expect(screen.queryByRole('dialog')).toBeNull()
    fireEvent.keyDown(window, { key: '?' })
    expect(screen.getByRole('dialog')).toBeTruthy()
    expect(screen.getByText('Apps')).toBeTruthy()
    expect(screen.queryByText('DNS')).toBeNull()
  })

  it('lists the home, projects and sidebar keys', () => {
    render(<Harness />)
    fireEvent.keyDown(window, { key: '?' })
    expect(screen.getByText('Home')).toBeTruthy()
    expect(screen.getByText('Projects')).toBeTruthy()
    expect(screen.getByText('shortcutsSheet.sidebar')).toBeTruthy()
  })

  it('lists the inbox and app page keys', () => {
    render(<Harness />)
    fireEvent.keyDown(window, { key: '?' })
    for (const group of ['inbox', 'app']) {
      expect(
        screen.getByRole('region', {
          name: `shortcutsSheet.groups.${group}`,
        }),
      ).toBeTruthy()
    }
    expect(screen.getByText('shortcutsSheet.archive')).toBeTruthy()
    expect(screen.getByText('shortcutsSheet.copyUrl')).toBeTruthy()
  })

  it('lists the canvas map group', () => {
    render(<Harness />)
    fireEvent.keyDown(window, { key: '?' })
    expect(
      screen.getByRole('region', { name: 'shortcutsSheet.groups.canvas' }),
    ).toBeTruthy()
    expect(screen.getByText('shortcutsSheet.canvasPan')).toBeTruthy()
  })

  it('ignores ? typed inside an input', () => {
    render(<Harness />)
    fireEvent.keyDown(screen.getByLabelText('name'), { key: '?' })
    expect(screen.queryByRole('dialog')).toBeNull()
  })
})
