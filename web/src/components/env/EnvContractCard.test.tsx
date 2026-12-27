import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import type { ReactNode } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import commonEn from '../../locales/en/common.json'
import envContractEn from '../../locales/en/envContract.json'
import type { AppDetail } from '../../types/appDetail'
import { EnvContractCard } from './EnvContractCard'
import { EnvContractFailure } from './EnvContractFailure'
import { createTestQueryClient } from '@/test/testQueryClient'

const toastAdd = vi.fn()
vi.mock('@/components/ui/toast', () => ({
  toast: { add: (t: unknown) => toastAdd(t) as unknown },
}))
vi.mock('../../hooks/useBrand', () => ({
  useBrand: () => ({ BinaryName: 'testbin' }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, ...rest }: { children: ReactNode }) => (
    <a href="/x" {...rest}>
      {children}
    </a>
  ),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['common', 'envContract'],
  defaultNS: 'common',
  resources: { en: { common: commonEn, envContract: envContractEn } },
  interpolation: { escapeValue: false },
})

const app = { name: 'web', env: { PORT: 'abc' } } as unknown as AppDetail

interface Fake {
  rules: unknown
  violations: unknown
  mode: string
  putStatus: number
}
let fake: Fake
const fetchMock = vi.fn()

function renderUi(ui: ReactNode) {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>{ui}</I18nextProvider>
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  toastAdd.mockReset()
  fetchMock.mockReset()
  fake = { rules: [], violations: [], mode: 'warn', putStatus: 200 }
  fetchMock.mockImplementation((url: string, init?: RequestInit) => {
    if (url.endsWith('/check')) {
      return Promise.resolve(
        Response.json({ mode: fake.mode, violations: fake.violations }),
      )
    }
    if (init?.method === 'PUT') {
      if (fake.putStatus !== 200) {
        return Promise.resolve(
          Response.json({ error: 'bad rule' }, { status: fake.putStatus }),
        )
      }
      return Promise.resolve(Response.json({ rules: [] }))
    }
    return Promise.resolve(
      Response.json({ rules: fake.rules, mode: fake.mode }),
    )
  })
  vi.stubGlobal('fetch', fetchMock)
})

describe('EnvContractCard', () => {
  it('reads null lists as empty and shows the empty state', async () => {
    fake.rules = null
    fake.violations = null
    renderUi(<EnvContractCard app={app} onFix={vi.fn()} />)
    expect(await screen.findByText(/No rules yet, so nothing/)).toBeTruthy()
    expect(screen.getByText(/No rules yet. Add one/)).toBeTruthy()
  })

  it.each([
    ['off', 'Off'],
    ['warn', 'Warn only'],
    ['block', 'Blocks deploys'],
  ])('shows the %s mode in plain words', async (mode, label) => {
    fake.mode = mode
    renderUi(<EnvContractCard app={app} onFix={vi.fn()} />)
    expect(await screen.findByText(label)).toBeTruthy()
  })

  it('lists rules with their source and fixes a violation', async () => {
    fake.rules = [
      {
        key: 'PORT',
        required: true,
        format: 'port',
        secret: false,
        source: 'template',
      },
      {
        key: 'DB_PASS',
        required: true,
        format: '',
        secret: true,
        source: 'manual',
      },
    ]
    fake.violations = [
      { key: 'PORT', kind: 'malformed', reason: 'not a port number' },
      { key: 'API_KEY', kind: 'missing', reason: 'required key is not set' },
      { key: 'DB_PASS', kind: 'not_secret_but_sensitive', reason: 'plain env' },
    ]
    const onFix = vi.fn()
    renderUi(<EnvContractCard app={app} onFix={onFix} />)
    expect(await screen.findByText('not a port number')).toBeTruthy()
    expect(screen.getByText('Template')).toBeTruthy()

    await userEvent.click(screen.getByRole('button', { name: 'Fix value' }))
    expect(onFix).toHaveBeenLastCalledWith({
      key: 'PORT',
      action: 'focus',
      reason: 'not a port number',
    })
    await userEvent.click(screen.getByRole('button', { name: 'Add key' }))
    expect(onFix).toHaveBeenLastCalledWith({
      key: 'API_KEY',
      action: 'focus',
      reason: undefined,
    })
    await userEvent.click(
      screen.getByRole('button', { name: 'Convert to secret' }),
    )
    expect(onFix).toHaveBeenLastCalledWith({
      key: 'DB_PASS',
      action: 'convert',
      reason: undefined,
    })
  })

  it('never renders env values', async () => {
    fake.violations = [{ key: 'PORT', kind: 'malformed', reason: 'bad' }]
    renderUi(<EnvContractCard app={app} onFix={vi.fn()} />)
    await screen.findByText('bad')
    expect(document.body.textContent).not.toContain('abc')
  })

  it('edits rules, validates the key and saves with PUT', async () => {
    renderUi(<EnvContractCard app={app} onFix={vi.fn()} />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Edit rules' }),
    )
    await userEvent.click(screen.getByRole('button', { name: 'Add rule' }))
    await userEvent.type(screen.getByLabelText('Key'), '1bad')
    expect(screen.getByRole('alert').textContent).toMatch(/letters, digits/)
    expect(
      screen.getByRole<HTMLButtonElement>('button', { name: 'Save rules' })
        .disabled,
    ).toBe(true)
    await userEvent.clear(screen.getByLabelText('Key'))
    await userEvent.type(screen.getByLabelText('Key'), 'PORT')
    await userEvent.selectOptions(screen.getByLabelText('Format'), 'port')
    await userEvent.click(screen.getByRole('button', { name: 'Save rules' }))
    await waitFor(() => {
      expect(toastAdd).toHaveBeenCalledWith(
        expect.objectContaining({ type: 'success' }),
      )
    })
    const put = fetchMock.mock.calls.find(
      (c) => (c[1] as RequestInit | undefined)?.method === 'PUT',
    )
    expect(JSON.parse((put?.[1] as RequestInit).body as string)).toEqual({
      rules: [
        {
          key: 'PORT',
          required: true,
          format: 'port',
          secret: false,
          source: 'manual',
        },
      ],
    })
  })

  it('shows an error toast when saving fails', async () => {
    fake.putStatus = 400
    renderUi(<EnvContractCard app={app} onFix={vi.fn()} />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Edit rules' }),
    )
    await userEvent.click(screen.getByRole('button', { name: 'Add rule' }))
    await userEvent.type(screen.getByLabelText('Key'), 'PORT')
    await userEvent.click(screen.getByRole('button', { name: 'Save rules' }))
    await waitFor(() => {
      expect(toastAdd).toHaveBeenCalledWith(
        expect.objectContaining({ type: 'error', title: 'bad rule' }),
      )
    })
  })

  it('shows the CLI command without opening anything', async () => {
    renderUi(<EnvContractCard app={app} onFix={vi.fn()} />)
    expect(await screen.findByText(/apps env contract check web/)).toBeVisible()
  })

  it('virtualizes long violation lists', async () => {
    fake.violations = Array.from({ length: 80 }, (_, i) => ({
      key: `K${String(i)}`,
      kind: 'missing',
      reason: 'required key is not set',
    }))
    renderUi(<EnvContractCard app={app} onFix={vi.fn()} />)
    const list = await screen.findByRole('list', { name: 'Violations' })
    // jsdom has no layout, so a virtualized list renders fewer rows than items.
    expect(list.querySelectorAll('li').length).toBeLessThan(80)
  })
})

describe('EnvContractFailure', () => {
  const blocked =
    'deploy: service "web": env contract not met, deploy stopped before any container changed: PORT (malformed: not a port number); API_KEY (missing: required key is not set)'

  it('lists key names and reasons with a fix link', () => {
    renderUi(
      <EnvContractFailure
        appName="web"
        code="env_contract_blocked"
        message={blocked}
      />,
    )
    expect(screen.getByText('PORT')).toBeTruthy()
    expect(screen.getByText('not a port number')).toBeTruthy()
    expect(screen.getByText('API_KEY')).toBeTruthy()
    expect(screen.getByText('Fix in env editor')).toBeTruthy()
    expect(screen.getByText('Check from the CLI')).toBeTruthy()
  })

  it('renders nothing for other failures', () => {
    const { container } = renderUi(
      <EnvContractFailure
        appName="web"
        code="image_pull_failed"
        message={blocked}
      />,
    )
    expect(container.textContent).toBe('')
  })
})
