import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { useState } from 'react'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import clustersEn from '../../locales/en/clusters.json'
import { useK8sTargetState } from '../../lib/k8sTarget'
import { K8sTargetFields } from './K8sTargetFields'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))
vi.mock('../../lib/k8sTarget', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/k8sTarget')>()),
  useAppTargetEnabled: () => true,
}))
vi.mock('../../queries/clusters', () => ({
  useClusters: () => ({ data: [{ name: 'c1' }, { name: 'c2' }] }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['clusters'],
  defaultNS: 'clusters',
  resources: { en: { clusters: clustersEn } },
  interpolation: { escapeValue: false },
})

function Host() {
  const [open, setOpen] = useState(true)
  const [target, setTarget] = useK8sTargetState(open)
  return (
    <>
      <button
        type="button"
        onClick={() => {
          setOpen((o) => !o)
        }}
      >
        toggle
      </button>
      {open ? <K8sTargetFields value={target} onChange={setTarget} /> : null}
    </>
  )
}

describe('K8sTargetFields in a reopened dialog', () => {
  it('clears the chosen target when the dialog closes and reopens', async () => {
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <I18nextProvider i18n={i18n}>
          <Host />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    const box = () =>
      screen.getByRole('checkbox', { name: 'Deploy to a Kubernetes cluster' })
    await user.click(box())
    await user.selectOptions(screen.getByLabelText('Cluster'), 'c2')
    expect(screen.getByLabelText('Cluster')).toHaveValue('c2')

    await user.click(screen.getByRole('button', { name: 'toggle' }))
    await user.click(screen.getByRole('button', { name: 'toggle' }))

    expect(box()).not.toBeChecked()
    expect(screen.queryByLabelText('Cluster')).not.toBeInTheDocument()
  })
})
