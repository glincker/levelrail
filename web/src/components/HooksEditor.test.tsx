import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import deployHooks from '../locales/en/deployHooks.json'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { HooksEditor } from './HooksEditor'
import type { AppDetail } from '../types/appDetail'

const mutate = vi.hoisted(() => vi.fn())

vi.mock('../queries/apps', () => ({
  useUpdateApp: () => ({ mutate, isPending: false, isError: false }),
}))
vi.mock('../queries/appHookRuns', () => ({
  useAppHookRuns: () => ({ data: undefined }),
}))
vi.mock('../hooks/useRestartRequiredToast', () => ({
  useRestartRequiredToast: () => vi.fn(),
}))
vi.mock('./MigrationSafetyPanel', () => ({ MigrationSafetyPanel: () => null }))

void i18next.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { deployHooks: deployHooks } },
  interpolation: { escapeValue: false },
})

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

  it('sends only hooks so a stale image is not saved back', async () => {
    const app = { name: 'web', image: 'web:1' } as unknown as AppDetail
    render(<HooksEditor app={app} />)
    await userEvent.type(screen.getByLabelText('Pre-deploy command'), 'true')
    await userEvent.click(screen.getByRole('button', { name: /save/i }))
    await waitFor(() =>
      expect(mutate).toHaveBeenCalledWith(
        { name: 'web', hooks: { pre_deploy: 'true', post_deploy: undefined } },
        expect.anything(),
      ),
    )
  })
})
