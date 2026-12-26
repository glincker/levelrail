import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import type { ReactNode } from 'react'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import { DeployStepNav } from './DeployStepNav'
import detailEn from '../../locales/en/deployDetail.json'
import type { DeployAttempt } from '../../types/deployAttempt'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    params,
  }: {
    children: ReactNode
    params: { deployId: string }
  }) => <a href={`/${params.deployId}`}>{children}</a>,
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['deployDetail'],
  defaultNS: 'deployDetail',
  resources: { en: { deployDetail: detailEn } },
  interpolation: { escapeValue: false },
})

const attempts = ['d3', 'd2', 'd1'].map(
  (id) => ({ id, image: `app:${id}` }) as DeployAttempt,
)

function renderNav(deployId: string) {
  render(
    <I18nextProvider i18n={testI18n}>
      <DeployStepNav appName="api" attempts={attempts} deployId={deployId} />
    </I18nextProvider>,
  )
}

describe('DeployStepNav', () => {
  it('links both neighbours from the middle of the history', () => {
    renderNav('d2')
    expect(screen.getByRole('link', { name: /Older: app:d1/ })).toHaveAttribute(
      'href',
      '/d1',
    )
    expect(screen.getByRole('link', { name: /Newer: app:d3/ })).toHaveAttribute(
      'href',
      '/d3',
    )
  })

  it('offers no newer link on the newest deploy', () => {
    renderNav('d3')
    expect(screen.getAllByRole('link')).toHaveLength(1)
  })

  it('renders nothing for a deploy outside the loaded history', () => {
    renderNav('gone')
    expect(screen.queryByRole('navigation')).toBeNull()
  })
})
