import { QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import domainProxy from '../../locales/en/domainProxy.json'
import { appKeys } from '../../queries/apps'
import { nodeKeys } from '../../queries/nodes'
import { createTestQueryClient } from '../../test/testQueryClient'
import { DomainServingPath } from './DomainServingPath'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { domainProxy } },
  interpolation: { escapeValue: false },
})

function renderPath(app: object) {
  const client = createTestQueryClient()
  client.setQueryDefaults(['apps'], { staleTime: Infinity })
  client.setQueryDefaults(nodeKeys.all, { staleTime: Infinity })
  client.setQueryData(appKeys.detail('web'), app)
  client.setQueryData(nodeKeys.list(), [
    { id: 'n1', name: 'control-1', is_local: true },
    { id: 'n2', name: 'worker-2', is_local: false },
  ])
  render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={testI18n}>
        <DomainServingPath appName="web" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('DomainServingPath', () => {
  it('shows both servers for a remote app', () => {
    renderPath({ node_id: 'n2', node_name: 'worker-2' })
    const path = screen.getByRole('region', {
      name: 'Path from the internet to the app',
    })
    expect(path).toHaveTextContent('control-1')
    expect(path).toHaveTextContent('worker-2')
    expect(path).toHaveTextContent(
      'control-1 answers on ports 80 and 443 and forwards requests to worker-2.',
    )
  })

  it('shows one server for a local app', () => {
    renderPath({ node_name: 'control-1', node_is_local: true })
    expect(screen.getByText('answers and runs the app')).toBeInTheDocument()
    expect(screen.queryByText('worker-2')).not.toBeInTheDocument()
  })
})
