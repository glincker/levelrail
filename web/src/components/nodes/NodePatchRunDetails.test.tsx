import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import nodePatchEn from '../../locales/en/nodePatch.json'
import patchAppsEn from '../../locales/en/patchApps.json'
import type { PatchRun } from '../../queries/nodePatch'
import { PatchRunDetails } from './NodePatchRunDetails'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['nodePatch', 'patchApps'],
  defaultNS: 'nodePatch',
  resources: { en: { nodePatch: nodePatchEn, patchApps: patchAppsEn } },
  interpolation: { escapeValue: false },
})

const run: PatchRun = {
  id: 'r1',
  node_id: 'n1',
  actor: 'root',
  manager: 'apt',
  include_all: false,
  reboot_if_required: false,
  status: 'succeeded',
  started_at: '2026-01-01T00:00:00Z',
  packages: [],
  held: [],
  exit_code: 0,
  output_tail: 'ok',
  reboot_required: false,
  reboot_scheduled: false,
  apps_before: ['web', 'api'],
}

describe('PatchRunDetails apps', () => {
  it('says which apps did not come back', () => {
    const { rerender } = render(
      <PatchRunDetails run={{ ...run, apps_checking: true }} />,
    )
    expect(screen.getByText('Checking that apps came back')).toBeInTheDocument()
    rerender(<PatchRunDetails run={{ ...run, apps_down: ['api'] }} />)
    expect(screen.getByRole('alert')).toHaveTextContent(
      'Apps did not come back: api',
    )
    rerender(<PatchRunDetails run={run} />)
    expect(screen.getByText('Apps back up: web, api')).toBeInTheDocument()
  })
})
