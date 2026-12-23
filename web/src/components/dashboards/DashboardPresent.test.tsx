import { act, fireEvent, render, screen } from '@testing-library/react'
import { I18nextProvider } from 'react-i18next'
import i18n from 'i18next'
import {
  afterEach,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from 'vitest'
import present from '@/locales/en/present.json'
import dashboards from '@/locales/en/dashboards.json'
import { PresentStage, type PresentBoard } from './DashboardPresent'

const motion = vi.hoisted(() => ({ reduced: false }))
vi.mock('@/hooks/usePrefersReducedMotion', () => ({
  usePrefersReducedMotion: () => motion.reduced,
}))

const instance = i18n.createInstance()
beforeAll(async () => {
  await instance.init({
    lng: 'en',
    resources: { en: { present, dashboards } },
  })
})

const boards: PresentBoard[] = ['One', 'Two'].map((name) => ({
  id: name,
  name,
  doc: { version: 1, name, widgets: [] },
}))

function show(onExit = vi.fn()) {
  render(
    <I18nextProvider i18n={instance}>
      <PresentStage boards={boards} seconds={10} onExit={onExit} />
    </I18nextProvider>,
  )
  return onExit
}

const heading = () => screen.getByRole('heading').textContent
const tick = () =>
  act(() => {
    vi.advanceTimersByTime(10_000)
  })

describe('PresentStage', () => {
  beforeEach(() => {
    motion.reduced = false
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('rotates boards and closes on Escape', () => {
    const onExit = show()
    expect(heading()).toBe('One')
    tick()
    expect(heading()).toBe('Two')
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    expect(onExit).toHaveBeenCalled()
  })

  it('pauses while the board has focus', () => {
    show()
    act(() => {
      screen.getByRole('region').focus()
    })
    tick()
    expect(heading()).toBe('One')
  })

  it('does not rotate with reduced motion, arrows still step', () => {
    motion.reduced = true
    show()
    tick()
    expect(heading()).toBe('One')
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'ArrowRight' })
    expect(heading()).toBe('Two')
  })
})
