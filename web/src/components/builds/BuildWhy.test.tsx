import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import buildCenterEn from '../../locales/en/buildCenter.json'
import type { BuildRow } from '../../queries/buildCenter'
import { BuildWhy } from './BuildWhy'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['buildCenter'],
  defaultNS: 'buildCenter',
  resources: { en: { buildCenter: buildCenterEn } },
  interpolation: { escapeValue: false },
})

function renderWhy(row: Partial<BuildRow>) {
  return render(
    <I18nextProvider i18n={testI18n}>
      <BuildWhy row={{ status: 'failed', ...row } as BuildRow} />
    </I18nextProvider>,
  )
}

describe('BuildWhy', () => {
  it('opens the explanation, suggestion and raw error', async () => {
    renderWhy({
      error: 'exit status 1',
      hint: {
        code: 'oom',
        title: 'Out of memory',
        explanation: 'The build was killed.',
        suggestion: 'Raise the build memory limit.',
      },
    })
    await userEvent.click(screen.getByRole('button', { name: 'Out of memory' }))

    expect(await screen.findByText('The build was killed.')).toBeInTheDocument()
    expect(
      screen.getByText('Raise the build memory limit.'),
    ).toBeInTheDocument()
    expect(screen.getByText('exit status 1')).toBeInTheDocument()
  })

  it('offers the error of a failed build with no hint', async () => {
    renderWhy({ error: 'no Dockerfile found' })
    await userEvent.click(screen.getByRole('button', { name: 'Why it failed' }))

    expect(await screen.findByText('no Dockerfile found')).toBeInTheDocument()
  })

  it('renders nothing for a clean build', () => {
    const { container } = renderWhy({ status: 'succeeded' })
    expect(container).toBeEmptyDOMElement()
  })
})
