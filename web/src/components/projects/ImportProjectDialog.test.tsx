import type { ReactNode } from 'react'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import ImportProjectDialog from './ImportProjectDialog'
import en from '../../locales/en/projectImport.json'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a href="/">{children}</a>,
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['projectImport'],
  defaultNS: 'projectImport',
  resources: { en: { projectImport: en } },
  interpolation: { escapeValue: false },
})

const plan = {
  project: 'shop',
  source_project: 'shop',
  source_version: '2.0.0',
  secrets_included: false,
  secrets_applied: false,
  creates: [{ kind: 'App', name: 'web' }],
  conflicts: [] as { kind: string; name: string; detail: string }[],
  manual_steps: [],
  hash: 'h1',
}

type Call = { url: string; body: Record<string, unknown> }

function setup(answer: (call: Call) => { status?: number; body: unknown }) {
  const calls: Call[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method !== 'POST') return Promise.resolve(Response.json([]))
      const call = {
        url,
        body: JSON.parse(init.body as string) as Record<string, unknown>,
      }
      calls.push(call)
      const { status = 200, body } = answer(call)
      return Promise.resolve(Response.json(body, { status }))
    }),
  )
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <ImportProjectDialog onClose={() => {}} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  return { calls, user: userEvent.setup() }
}

const archive = () => new File([new Uint8Array([0x1f, 0x8b, 0x08])], 'shop.lrx')
const fileInput = () => screen.findByLabelText('Project archive (.lrx)')

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('ImportProjectDialog', () => {
  it('blocks on conflicts, reviews the new name, then imports that plan', async () => {
    const { calls, user } = setup(({ url, body }) => {
      if (url.endsWith('/import')) {
        return {
          body: {
            plan: { ...plan, project: 'shop2', hash: 'h2' },
            result: { results: [], applied: 1, failed: 0, skipped: 0 },
          },
        }
      }
      return body.rename
        ? { body: { plan: { ...plan, project: 'shop2', hash: 'h2' } } }
        : {
            body: {
              plan: {
                ...plan,
                conflicts: [{ kind: 'App', name: 'web', detail: 'exists' }],
              },
            },
          }
    })
    await user.upload(await fileInput(), archive())
    expect(await screen.findByText('App web: exists')).toBeTruthy()
    expect(
      screen.getByRole('button', { name: 'Import project' }),
    ).toBeDisabled()

    await user.type(screen.getByLabelText('Project name'), 'shop2')
    await user.click(screen.getByRole('button', { name: 'Review' }))
    const go = await screen.findByRole('button', { name: 'Import project' })
    await waitFor(() => expect(go).toBeEnabled())
    await user.click(go)

    expect(await screen.findByText('Imported shop2')).toBeTruthy()
    expect(calls.at(-1)).toEqual({
      url: '/api/v1/projects/import',
      body: { archive: 'H4sI', rename: 'shop2', expected_plan_hash: 'h2' },
    })
  })

  it('refuses a file that is not an archive without uploading it', async () => {
    const { calls, user } = setup(() => ({ body: { plan } }))
    await user.upload(await fileInput(), new File(['plain tar'], 'shop.lrx'))
    expect(await screen.findByText(en.notArchive)).toBeTruthy()
    expect(calls).toEqual([])
  })

  it('clears the new name when another archive is picked', async () => {
    const { calls, user } = setup(() => ({ body: { plan } }))
    await user.upload(await fileInput(), archive())
    await user.type(await screen.findByLabelText('Project name'), 'shop2')
    await user.upload(await fileInput(), archive())
    await waitFor(() => expect(calls).toHaveLength(2))
    expect(calls[1]?.body).toEqual({ archive: 'H4sI' })
    expect(await screen.findByLabelText('Project name')).toHaveValue('')
  })
})
