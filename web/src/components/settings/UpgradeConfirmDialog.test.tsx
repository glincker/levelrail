import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import updatesEn from '../../locales/en/updates.json'
import safetyEn from '../../locales/en/upgradeSafety.json'
import type { SelfUpgradePlan } from '../../queries/selfUpgrade'
import { UpgradeConfirmDialog } from './UpgradeConfirmDialog'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['updates', 'upgradeSafety'],
  defaultNS: 'updates',
  resources: { en: { updates: updatesEn, upgradeSafety: safetyEn } },
  interpolation: { escapeValue: false },
})

const plan: SelfUpgradePlan = {
  current_version: 'v0.7.0',
  target_version: 'v0.8.0',
  breaking: [],
  notes_available: true,
  can_apply: true,
  command: '',
  steps: [],
  downtime_seconds: 20,
}

function renderDialog(skipBackup: boolean) {
  render(
    <I18nextProvider i18n={i18n}>
      <UpgradeConfirmDialog
        open
        onOpenChange={() => undefined}
        plan={plan}
        pending={false}
        onConfirm={() => undefined}
        skipBackup={skipBackup}
      />
    </I18nextProvider>,
  )
}

describe('UpgradeConfirmDialog', () => {
  it('shows downtime, backup and automatic undo', () => {
    renderDialog(false)
    expect(screen.getByText(/About 20 s offline/)).toBeTruthy()
    expect(screen.getByText(/A backup of the control plane/)).toBeTruthy()
    expect(screen.getByText(/its data come back/)).toBeTruthy()
  })

  it('does not promise a backup or data rollback when skipped', () => {
    renderDialog(true)
    expect(screen.getByText(/No restore point will be created/)).toBeTruthy()
    expect(screen.queryByText(/A backup of the control plane/)).toBeNull()
    expect(screen.queryByText(/its data come back/)).toBeNull()
  })
})
