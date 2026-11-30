import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import clustersEn from '../../locales/en/clusters.json'
import { ApiError } from '../../lib/apiError'
import { EMPTY_K8S_TARGET, targetErrorKey } from '../../lib/k8sTarget'
import { K8sTargetError, K8sTargetFields } from './K8sTargetFields'
import { createTestQueryClient } from '@/test/testQueryClient'

const root = vi.hoisted(() => ({ isRoot: true, enabled: true }))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => root.isRoot }))
vi.mock('../../lib/k8sTarget', async (importOriginal) => ({
  ...(await importOriginal<typeof import('../../lib/k8sTarget')>()),
  useAppTargetEnabled: () => root.enabled,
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

function wrap(value = EMPTY_K8S_TARGET) {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <K8sTargetFields value={value} onChange={vi.fn()} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('K8sTargetFields', () => {
  it('offers the choice to root when the setting is on', () => {
    root.isRoot = true
    root.enabled = true
    wrap()
    expect(
      screen.getByRole('checkbox', { name: 'Deploy to a Kubernetes cluster' }),
    ).toBeInTheDocument()
  })

  it('shows the picker and namespace once chosen', () => {
    wrap({ enabled: true, cluster: 'c1', namespace: 'default' })
    expect(screen.getByLabelText('Cluster')).toHaveValue('c1')
    expect(screen.getByLabelText('Namespace')).toHaveValue('default')
  })

  it('renders nothing for a non-root user or when the setting is off', () => {
    root.isRoot = false
    const { container } = wrap()
    expect(container).toBeEmptyDOMElement()
    root.isRoot = true
    root.enabled = false
    const second = wrap()
    expect(second.container).toBeEmptyDOMElement()
  })

  it('maps the target error codes to plain messages', () => {
    const err = new ApiError(403, 'x', { code: 'k8s_app_target_disabled' })
    expect(targetErrorKey(err)).toBe('disabled')
    expect(targetErrorKey(new ApiError(400, 'x'))).toBeNull()
    render(
      <I18nextProvider i18n={i18n}>
        <K8sTargetError suffix="immutable" />
      </I18nextProvider>,
    )
    expect(screen.getByRole('alert')).toHaveTextContent(/cannot move/)
  })
})
