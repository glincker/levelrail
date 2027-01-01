import { fireEvent, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { RecoveryTimeline } from './RecoveryTimeline'

const status = {
  enabled: true,
  has_base_backup: true,
  enabled_at: '2026-01-01T00:00:00.000Z',
  window_start: '2026-01-02T00:00:00.000Z',
  window_end: '2026-01-03T00:00:00.000Z',
}

describe('RecoveryTimeline', () => {
  it('hands over the moment chosen inside the window', async () => {
    const onPick = vi.fn()
    renderWithQueryI18n(
      <RecoveryTimeline status={status} backups={[]} onPick={onPick} />,
    )
    fireEvent.change(screen.getByRole('slider'), {
      target: { value: String(Date.parse('2026-01-02T12:00:00.000Z')) },
    })
    await userEvent.click(
      screen.getByRole('button', { name: 'Restore to this time' }),
    )
    expect(onPick).toHaveBeenCalledWith('2026-01-02T12:00:00.000Z')
  })

  it('shows nothing without a recoverable window', () => {
    const { container } = renderWithQueryI18n(
      <RecoveryTimeline
        status={{ enabled: true, has_base_backup: false }}
        backups={[]}
      />,
    )
    expect(container.querySelector('section')).toBeNull()
  })
})
