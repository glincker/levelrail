import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import deploysEn from '../locales/en/deploys.json'
import type { DeployCompare } from '../types/deployCompare'
import { DeployWhatChanged } from './DeployWhatChanged'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['deploys'],
  defaultNS: 'deploys',
  resources: { en: { deploys: deploysEn } },
  interpolation: { escapeValue: false },
})

const side = { is_current: false, image: 'web:1' }
const base: DeployCompare = {
  service_name: 'web',
  from: side,
  to: side,
  changes: [],
  unsnapshotted_fields: [],
  note: '',
}

function renderPanel(compare: DeployCompare) {
  return render(
    <I18nextProvider i18n={i18n}>
      <DeployWhatChanged compare={compare} />
    </I18nextProvider>,
  )
}

describe('DeployWhatChanged', () => {
  it('lists added, removed and changed packages and the size delta', () => {
    renderPanel({
      ...base,
      packages: {
        state: 'ok',
        added: [{ name: 'zlib', version: '1.3' }],
        removed: [{ name: 'left-pad', version: '1.0.0' }],
        changed: [{ name: 'openssl', from: '3.0.1', to: '3.0.2' }],
        truncated: false,
      },
      image_size: {
        from_bytes: 1048576,
        to_bytes: 2097152,
        delta_bytes: 1048576,
      },
      migrations: ['A pre-deploy command runs before this release starts.'],
    })
    expect(screen.getByText('1 added, 1 removed, 1 changed')).toBeTruthy()
    expect(screen.getByText(/openssl 3.0.1/)).toBeTruthy()
    expect(screen.getByText(/1\.0 MiB to 2\.0 MiB \(\+1\.0 MiB\)/)).toBeTruthy()
    expect(screen.getByText(/pre-deploy command/)).toBeTruthy()
  })

  it('explains an unscanned side instead of showing an empty diff', () => {
    renderPanel({
      ...base,
      packages: {
        state: 'not_scanned',
        note: 'No package list was recorded for the earlier deploy.',
        added: [],
        removed: [],
        changed: [],
        truncated: false,
      },
    })
    expect(screen.getByText(/No package list was recorded/)).toBeTruthy()
  })

  it('renders nothing for a control plane without the new sections', () => {
    const { container } = renderPanel(base)
    expect(container.textContent).toBe('')
  })
})
