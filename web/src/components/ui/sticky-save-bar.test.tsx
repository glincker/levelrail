import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { StickySaveBar } from './sticky-save-bar'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, opts?: { count?: number }) =>
      opts?.count === undefined ? key : `${key}:${opts.count}`,
  }),
}))

describe('StickySaveBar', () => {
  it('renders nothing when clean', () => {
    render(
      <StickySaveBar dirtyCount={0} onSave={vi.fn()} onDiscard={vi.fn()} />,
    )
    expect(screen.queryByRole('region')).toBeNull()
  })

  it('shows the count and wires Discard', () => {
    const onDiscard = vi.fn()
    render(
      <StickySaveBar dirtyCount={3} onSave={vi.fn()} onDiscard={onDiscard} />,
    )
    expect(screen.getByText(/changed:3/)).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: /discard/i }))
    expect(onDiscard).toHaveBeenCalledOnce()
  })

  it('saves on Cmd+S while dirty', () => {
    const onSave = vi.fn()
    render(<StickySaveBar dirtyCount={1} onSave={onSave} onDiscard={vi.fn()} />)
    fireEvent.keyDown(window, { key: 's', metaKey: true })
    expect(onSave).toHaveBeenCalledOnce()
  })
})
