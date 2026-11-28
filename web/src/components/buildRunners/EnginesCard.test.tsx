import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import deploysEn from '../../locales/en/deploys.json'
import { EnginesCard } from './EnginesCard'
import type { BuildRunnersView } from '../../queries/buildRunners'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['deploys'],
  defaultNS: 'deploys',
  resources: { en: { deploys: deploysEn } },
  interpolation: { escapeValue: false },
})

const caps = {
  stage_events: true,
  per_stage_cache: false,
  cancel: true,
  rootless: true,
  needs_daemon: false,
  platforms: ['linux/amd64'],
}

const view: BuildRunnersView = {
  strategy: 'first',
  driver: 'ko',
  pick_reason: 'first online build node edge',
  runners: [
    {
      id: 'e1',
      name: 'edge',
      kind: 'node',
      status: 'ready',
      health: 'ok',
      slots_used: 0,
      slots_total: 2,
      waiting: 0,
      load: 0,
      pressure: 'ok',
      labels: null,
      elastic: true,
      picked: true,
      driver_capabilities: [{ name: 'ko', capabilities: caps }],
    },
    {
      id: 'o1',
      name: 'old',
      kind: 'node',
      status: 'ready',
      health: 'ok',
      slots_used: 0,
      slots_total: 2,
      waiting: 0,
      load: 0,
      pressure: 'ok',
      labels: null,
      driver_skip: 'does not offer the requested build driver ko',
      driver_capabilities: [{ name: 'buildkit', capabilities: caps }],
    },
  ],
}

describe('EnginesCard', () => {
  it('shows drivers, capability chips, elastic and picked badges and skip reasons', () => {
    render(
      <I18nextProvider i18n={i18n}>
        <EnginesCard view={view} />
      </I18nextProvider>,
    )
    expect(screen.getAllByTestId('engine-row')).toHaveLength(2)
    expect(screen.getByText('Elastic')).toBeTruthy()
    expect(
      screen.getByText(/Next build: first online build node edge/),
    ).toBeTruthy()
    expect(screen.getAllByText('Rootless')).toHaveLength(2)
    expect(screen.getAllByText('linux/amd64')).toHaveLength(2)
    expect(
      screen.getByText(/does not offer the requested build driver ko/),
    ).toBeTruthy()
  })
})
