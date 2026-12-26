import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { HooksEditor } from './HooksEditor'
import type { AppDetail } from '../types/appDetail'

vi.mock('../queries/apps', () => ({
  useUpdateApp: () => ({ mutate: vi.fn(), isPending: false, isError: false }),
}))
vi.mock('../queries/appHookRuns', () => ({
  useAppHookRuns: () => ({ data: undefined }),
}))
vi.mock('../hooks/useRestartRequiredToast', () => ({
  useRestartRequiredToast: () => vi.fn(),
}))
vi.mock('./MigrationSafetyPanel', () => ({ MigrationSafetyPanel: () => null }))

function leaveBlocked() {
  const event = new Event('beforeunload', { cancelable: true })
  window.dispatchEvent(event)
  return event.defaultPrevented
}

describe('HooksEditor', () => {
  it('warns before an unsaved hook command is lost', async () => {
    render(<HooksEditor app={{ name: 'web' } as unknown as AppDetail} />)
    expect(leaveBlocked()).toBe(false)
    await userEvent.type(
      screen.getByLabelText('Pre-deploy command'),
      'rails db:migrate',
    )
    expect(leaveBlocked()).toBe(true)
  })
})
