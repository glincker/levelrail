import { fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import commonEn from '../../locales/en/common.json'
import settingsEn from '../../locales/en/settings.json'
import settingsIacEn from '../../locales/en/settingsIac.json'
import { InfrastructurePage } from './InfrastructurePage'
import { oversizedFile, unreadableFile } from '../../test/badFiles'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['common', 'settings'],
  defaultNS: 'common',
  resources: {
    en: { common: commonEn, settings: settingsEn, settingsIac: settingsIacEn },
  },
  interpolation: { escapeValue: false },
})

const planState = vi.hoisted(() => ({ error: null as Error | null }))
const planMutate = vi.hoisted(() => vi.fn())

vi.mock('../../queries/iac', () => ({
  IacIssuesError: class extends Error {
    issues: unknown[] = []
  },
  usePlanIac: () => ({
    mutate: planMutate,
    isPending: false,
    error: planState.error,
  }),
  useApplyIac: () => ({
    mutate: vi.fn(),
    reset: vi.fn(),
    isPending: false,
    data: undefined,
    error: null,
  }),
}))
vi.mock('../IacExportCard', () => ({ IacExportCard: () => null }))
vi.mock('../iac/IacStudio', () => ({
  IacStudio: ({ seed }: { seed?: { text: string } }) => (
    <pre data-testid="studio-seed">{seed?.text ?? ''}</pre>
  ),
}))
vi.mock('../IacExportButton', () => ({
  IacExportButton: ({ onExported }: { onExported: (y: string) => void }) => (
    <button type="button" onClick={() => onExported('kind: App\n')}>
      export-current
    </button>
  ),
}))
vi.mock('../iac/IacTemplateStrip', () => ({ IacTemplateStrip: () => null }))
vi.mock('../IacPlanView', () => ({
  IacPlanView: () => null,
  IacResultView: () => null,
}))

describe('InfrastructurePage', () => {
  it('opens the exported state in the Studio tab', async () => {
    planState.error = null
    render(<InfrastructurePage />)
    fireEvent.click(screen.getByText('export-current'))
    expect(await screen.findByTestId('studio-seed')).toHaveTextContent(
      'kind: App',
    )
  })

  it('shows the hero banner with the upload action before any file is added', () => {
    planState.error = null
    render(<InfrastructurePage />)
    expect(screen.getByTestId('page-banner-full')).toBeTruthy()
    expect(
      screen.getAllByRole('button', { name: 'Upload files' }),
    ).toHaveLength(1)
  })

  it('says which upload could not be read and adds nothing', async () => {
    planState.error = null
    render(<InfrastructurePage />)
    fireEvent.change(screen.getByLabelText('Upload files'), {
      target: {
        files: [oversizedFile('big.yaml'), unreadableFile('gone.yaml')],
      },
    })
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('big.yaml is too large to read here.')
    expect(alert).toHaveTextContent('gone.yaml could not be read.')
    expect(screen.getByTestId('page-banner-full')).toBeTruthy()
  })

  it('goes compact once YAML is pasted', () => {
    planState.error = null
    render(<InfrastructurePage />)
    fireEvent.change(screen.getByLabelText('YAML'), {
      target: { value: 'version: 1' },
    })
    expect(screen.getByTestId('page-banner-compact')).toBeTruthy()
  })

  it('offers Plan again when planning fails', () => {
    planState.error = new Error('bad yaml')
    render(<InfrastructurePage />)
    fireEvent.change(screen.getByLabelText('YAML'), {
      target: { value: 'version: 1' },
    })
    fireEvent.click(screen.getByRole('button', { name: /Plan again/ }))
    expect(planMutate).toHaveBeenCalledTimes(1)
  })
})
