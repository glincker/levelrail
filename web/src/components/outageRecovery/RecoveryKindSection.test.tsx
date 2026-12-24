import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/outageRecovery.json'
import type { RecoveryItem } from '../../lib/outageRecovery'
import { RecoveryKindSection } from './RecoveryKindSection'
import { initialRun } from './runState'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['outageRecovery'],
  defaultNS: 'outageRecovery',
  resources: { en: { outageRecovery: en } },
  interpolation: { escapeValue: false },
})

const item = (id: string, needsPick: boolean): RecoveryItem => ({
  kind: 'pipeline',
  id,
  app: 'web',
  name: id,
  status: 'failed',
  failed_at: '2026-01-01T00:00:00Z',
  failure: '',
  failures: 1,
  can_rerun: true,
  side_effects: needsPick ? ['deploys'] : ['runs_command'],
  needs_pick: needsPick,
})

describe('RecoveryKindSection', () => {
  it('ticks all but the hand picked rows and says how many', async () => {
    const onPick = vi.fn()
    render(
      <I18nextProvider i18n={testI18n}>
        <RecoveryKindSection
          section={{
            kind: 'pipeline',
            state: 'ok',
            more: false,
            items: [item('a', false), item('b', true)],
          }}
          run={{ ...initialRun, picked: { 'pipeline:a': false } }}
          onPick={onPick}
        />
      </I18nextProvider>,
    )
    expect(screen.getByText(/leaves out 1 item/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Tick all' }))
    expect(onPick).toHaveBeenCalledWith(['pipeline:a'], true)
  })
})
