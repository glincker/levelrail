import { QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import type { ComponentType } from 'react'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import commonEn from '../../locales/en/common.json'
import policiesEn from '../../locales/en/deployPolicies.json'
import { Route } from './deploy-policies'

vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal()),
  Link: () => null,
}))
vi.mock('../../components/settings/VacationFreezeCard', () => ({
  VacationFreezeCard: () => null,
}))
vi.mock('../../components/policy/TrustedSigners', () => ({
  TrustedSigners: () => null,
}))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))
vi.mock('../../queries/runtimeSettings', () => ({
  useRuntimeSettings: () => ({ data: undefined }),
}))

const orgRules = {
  forbid_privileged: { mode: 'enforce' },
  max_replicas: { mode: 'warn', limit: 3 },
  forbid_latest_tag: { mode: 'off' },
}

let projectList: { id: string; name: string }[] = []

const fetchMock = vi.fn((url: string, init?: RequestInit) => {
  const body = url.endsWith('/projects')
    ? projectList
    : url.endsWith('/environments')
      ? []
      : init?.method !== 'GET'
        ? { scope: 'org', scope_id: 'org', rules: {} }
        : [{ scope: 'org', scope_id: 'org', rules: orgRules }]
  return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }))
})

function calls(method: string) {
  return fetchMock.mock.calls.filter(([, init]) => init?.method === method)
}

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['deployPolicies', 'common'],
  defaultNS: 'common',
  resources: { en: { deployPolicies: policiesEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

async function renderPage() {
  const Page = Route.options.component as ComponentType
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <Page />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  await screen.findByRole('button', { name: 'Edit' })
}

beforeEach(() => {
  fetchMock.mockClear()
  projectList = []
  vi.stubGlobal('fetch', fetchMock)
})

describe('Deploy policies page', () => {
  it('prefills the org form and saves every stored rule back', async () => {
    await renderPage()
    expect(screen.getByDisplayValue('3')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Save policy' }))
    await waitFor(() => {
      expect(calls('PUT')).toHaveLength(1)
    })
    expect(JSON.parse(calls('PUT')[0]![1]?.body as string)).toEqual({
      rules: orgRules,
    })
  })

  it('does not carry rules over to another scope', async () => {
    await renderPage()
    await userEvent.click(screen.getByRole('combobox', { name: 'Scope' }))
    await userEvent.click(
      await screen.findByRole('option', { name: 'Project' }),
    )
    await userEvent.type(
      screen.getByLabelText('Project or environment id'),
      'proj_1',
    )
    expect(screen.queryByDisplayValue('3')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Save policy' }))
    await waitFor(() => {
      expect(calls('PUT')).toHaveLength(1)
    })
    expect(JSON.parse(calls('PUT')[0]![1]?.body as string)).toEqual({
      rules: {},
    })
  })

  it('picks a project by name and sends its id', async () => {
    projectList = [{ id: 'proj_1', name: 'Shop' }]
    await renderPage()
    await userEvent.click(screen.getByRole('combobox', { name: 'Scope' }))
    await userEvent.click(
      await screen.findByRole('option', { name: 'Project' }),
    )
    await userEvent.click(
      await screen.findByRole('combobox', { name: 'Project' }),
    )
    await userEvent.click(await screen.findByRole('option', { name: 'Shop' }))
    await userEvent.click(screen.getByRole('button', { name: 'Save policy' }))
    await waitFor(() => {
      expect(calls('PUT')).toHaveLength(1)
    })
    expect(calls('PUT')[0]![0]).toContain('proj_1')
  })

  it('asks before clearing and names the scope', async () => {
    await renderPage()
    await userEvent.click(screen.getByRole('button', { name: 'Clear scope' }))
    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent('Clear the policy for Organization?')
    expect(calls('DELETE')).toHaveLength(0)
    await userEvent.click(
      within(dialog).getByRole('button', { name: 'Clear scope' }),
    )
    await waitFor(() => {
      expect(calls('DELETE')).toHaveLength(1)
    })
  })
})
