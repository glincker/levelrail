import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import accessEn from '../../../locales/en/databaseAccess.json'
import commonEn from '../../../locales/en/common.json'
import copiesEn from '../../../locales/en/passwordCopies.json'
import type {
  DatabasePasswordRotation,
  PasswordCopies,
  PasswordCopyChoice,
} from '../../../queries/databasePasswordRotation'
import RotatePasswordDialog from './RotatePasswordDialog'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['passwordCopies', 'databaseAccess', 'common'],
  defaultNS: 'passwordCopies',
  resources: {
    en: {
      passwordCopies: copiesEn,
      databaseAccess: accessEn,
      common: commonEn,
    },
  },
  interpolation: { escapeValue: false },
})

const status: DatabasePasswordRotation = {
  database: 'main',
  engine: 'postgres',
  supported: true,
  restart_required: true,
  apps: ['billing'],
  suspended_apps: [],
  state: 'idle',
  interval_days: 0,
}

const plan: PasswordCopies = {
  database: 'main',
  plan_hash: 'h1',
  restricted: false,
  unchecked: [],
  held_apps: [],
  copies: [
    { app: 'billing', key: 'DATABASE_URL', source: 'secret', field: 'url' },
    { app: 'report', key: 'DSN', source: 'env', reason: 'address' },
  ],
}

function open(copies: PasswordCopies) {
  const rotations: (PasswordCopyChoice | undefined)[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      let out: object = status
      if (url.endsWith('/copies')) out = copies
      else if (init?.method === 'POST') {
        const body = JSON.parse(init.body as string) as {
          dry_run?: boolean
          copies?: PasswordCopyChoice
        }
        if (!body.dry_run) {
          rotations.push(body.copies)
          out = { ...status, restarted_apps: ['billing'] }
        }
      }
      return Promise.resolve(new Response(JSON.stringify(out)))
    }),
  )
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <RotatePasswordDialog databaseName="main" onClose={vi.fn()} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  return rotations
}

afterEach(() => {
  vi.unstubAllGlobals()
})

it('links what it can and rotates only after the copy left behind is accepted', async () => {
  const rotations = open(plan)
  const go = await screen.findByRole('button', {
    name: 'Link 1 copy and rotate',
  })
  expect(go).toBeDisabled()
  expect(screen.getByText(copiesEn.reason.address)).toBeInTheDocument()
  await userEvent.click(
    screen.getByRole('checkbox', { name: /keeps the old password/ }),
  )
  await userEvent.click(go)
  await screen.findByText('Password rotated. 1 app runs with the new password.')
  expect(rotations).toEqual([
    {
      plan_hash: 'h1',
      link: [{ app: 'billing', key: 'DATABASE_URL' }],
      keep: [{ app: 'report', key: 'DSN' }],
    },
  ])
})

it('gives no way on while an app must not be restarted', async () => {
  open({ ...plan, copies: [], held_apps: ['shop'] })
  expect(await screen.findByText(/waiting for approval: shop/)).toBeVisible()
  expect(screen.getByRole('button', { name: 'Rotate password' })).toBeDisabled()
})

it('gives no way on when the answer is restricted', async () => {
  open({ ...plan, copies: [], restricted: true })
  expect(await screen.findByText(copiesEn.restricted)).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Rotate password' })).toBeDisabled()
})
