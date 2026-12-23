import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { InfraCanvasNode } from '../topology/InfraCanvasNode'
import { LONG_PRESS_MS, LONG_PRESS_MOVE_PX } from '../../hooks/useLongPress'
import { CardQuickActions } from './CardQuickActions'
import type { ProjectTopologyNode } from '../../types/projectTopology'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))
vi.mock('../topology/InfraCanvasGlyph', () => ({ NodeGlyph: () => null }))

const restart = vi.hoisted(() => vi.fn())
const rollback = vi.hoisted(() => vi.fn())
vi.mock('@/queries/apps', () => ({
  useRestartApp: () => ({ mutate: restart, isPending: false, error: null }),
}))
vi.mock('@/queries/deployControl', () => ({
  useRollbackToDeploy: () => ({
    mutate: rollback,
    isPending: false,
    error: null,
  }),
}))
vi.mock('@/queries/deployGate', () => ({
  useRollbackTargets: () => ({
    data: [
      { deploy_id: 'live', image: 'web:2', live: true },
      { deploy_id: 'prev', image: 'web:1', live: false },
    ],
  }),
}))

const node = { id: 'app:web', kind: 'app', label: 'web' } as ProjectTopologyNode

function press(onLongPress: (id: string) => void) {
  const view = renderWithQueryI18n(
    <InfraCanvasNode
      node={node}
      position={{ x: 0, y: 0 }}
      health="healthy"
      scale={1}
      selected={false}
      onSelect={vi.fn()}
      onMove={vi.fn()}
      onMoveEnd={vi.fn()}
      onLongPress={onLongPress}
    />,
  )
  const card = view.getByRole('button', { name: /web/ })
  card.setPointerCapture = vi.fn()
  card.hasPointerCapture = () => false
  return card
}

const touch = { button: 0, pointerType: 'touch', pointerId: 1 }

describe('long press on a card', () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  it('opens after the delay', () => {
    const onLongPress = vi.fn()
    const card = press(onLongPress)
    fireEvent.pointerDown(card, { ...touch, clientX: 0, clientY: 0 })
    act(() => void vi.advanceTimersByTime(LONG_PRESS_MS - 1))
    expect(onLongPress).not.toHaveBeenCalled()
    act(() => void vi.advanceTimersByTime(1))
    expect(onLongPress).toHaveBeenCalledWith('app:web')
  })

  it('cancels when the finger travels', () => {
    const onLongPress = vi.fn()
    const card = press(onLongPress)
    fireEvent.pointerDown(card, { ...touch, clientX: 0, clientY: 0 })
    fireEvent.pointerMove(card, {
      ...touch,
      clientX: LONG_PRESS_MOVE_PX + 5,
      clientY: 0,
    })
    act(() => void vi.advanceTimersByTime(LONG_PRESS_MS * 2))
    expect(onLongPress).not.toHaveBeenCalled()
  })

  it('cancels on a second finger and ignores a mouse', () => {
    const onLongPress = vi.fn()
    const card = press(onLongPress)
    fireEvent.pointerDown(card, { ...touch, clientX: 0, clientY: 0 })
    fireEvent.pointerDown(document.body, { ...touch, pointerId: 2 })
    act(() => void vi.advanceTimersByTime(LONG_PRESS_MS * 2))
    expect(onLongPress).not.toHaveBeenCalled()
    fireEvent.pointerDown(card, {
      button: 0,
      pointerType: 'mouse',
      pointerId: 3,
    })
    act(() => void vi.advanceTimersByTime(LONG_PRESS_MS * 2))
    expect(onLongPress).not.toHaveBeenCalled()
  })
})

describe('CardQuickActions', () => {
  beforeEach(() => {
    restart.mockReset()
    rollback.mockReset()
  })

  function renderSheet(onLogs = vi.fn()) {
    renderWithQueryI18n(
      <CardQuickActions
        app="web"
        host="web.example.com"
        open
        onOpenChange={vi.fn()}
        onLogs={onLogs}
      />,
    )
    return onLogs
  }

  it('opens logs', () => {
    const onLogs = renderSheet()
    fireEvent.click(screen.getByRole('button', { name: 'Logs' }))
    expect(onLogs).toHaveBeenCalled()
  })

  it('restarts only after confirming', async () => {
    renderSheet()
    fireEvent.click(screen.getByRole('button', { name: 'Restart' }))
    expect(restart).not.toHaveBeenCalled()
    const buttons = await screen.findAllByRole('button', { name: 'Restart' })
    fireEvent.click(buttons.at(-1)!)
    expect(restart).toHaveBeenCalledWith('web', expect.anything())
  })

  it('rolls back to the previous release after confirming', async () => {
    renderSheet()
    fireEvent.click(screen.getByRole('button', { name: 'Roll back' }))
    expect(rollback).not.toHaveBeenCalled()
    const buttons = await screen.findAllByRole('button', { name: 'Roll back' })
    fireEvent.click(buttons.at(-1)!)
    expect(rollback).toHaveBeenCalledWith(
      { deployId: 'prev', confirm: false },
      expect.anything(),
    )
  })

  it('copies the URL', () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.assign(navigator, { clipboard: { writeText } })
    renderSheet()
    fireEvent.click(screen.getByRole('button', { name: 'Copy URL' }))
    expect(writeText).toHaveBeenCalledWith('https://web.example.com')
  })
})
