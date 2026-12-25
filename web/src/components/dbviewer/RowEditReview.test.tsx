import { useState } from 'react'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, expect, it, vi } from 'vitest'
import { RowEdits } from './RowEditReview'
import type { RowChange, RowEditState } from '../../queries/databaseRowEdit'
import rowEditEn from '../../locales/en/dbRowEdit.json'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['dbRowEdit'],
  defaultNS: 'dbRowEdit',
  resources: { en: { dbRowEdit: rowEditEn } },
  interpolation: { escapeValue: false },
})

afterEach(() => {
  vi.unstubAllGlobals()
  window.sessionStorage.clear()
})

function Harness({ pending = [] }: { pending?: RowChange[] }) {
  const [state, setState] = useState<RowEditState>({ pending, undo: [] })
  const [editing, setEditing] = useState<number | 'new' | null>(
    pending.length > 0 ? null : 0,
  )
  return (
    <RowEdits
      databaseName="main"
      schema="public"
      table="users"
      columns={[
        { name: 'id', kind: 'number', primaryKey: true },
        { name: 'name', kind: 'text', primaryKey: false },
      ]}
      rows={[['1', 'ada']]}
      selected={new Set()}
      editing={editing}
      onEditingChange={setEditing}
      state={state}
      onStateChange={setState}
    />
  )
}

it('reviews an edit before it is applied, then sends the reverse on undo', async () => {
  window.sessionStorage.setItem('lr.dbWrite.main', '0')
  const user = userEvent.setup()
  const undo = [
    {
      op: 'update',
      original: { id: '1', name: 'bob' },
      values: { name: 'ada' },
    },
  ]
  const bodies: unknown[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init: RequestInit) => {
      const body = JSON.parse(init.body as string) as { dry_run?: boolean }
      bodies.push(body)
      return Promise.resolve(
        new Response(
          JSON.stringify({
            applied: !body.dry_run,
            statements: ['UPDATE users'],
            undo: body.dry_run ? undefined : undo,
          }),
        ),
      )
    }),
  )
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <Harness />
      </I18nextProvider>
    </QueryClientProvider>,
  )

  const name = await screen.findByLabelText('name')
  await user.clear(name)
  await user.type(name, 'bob')
  await user.click(screen.getByRole('button', { name: rowEditEn.form.save }))
  await user.click(
    await screen.findByRole('button', { name: rowEditEn.review.open }),
  )
  const dialog = await screen.findByRole('dialog')
  expect(await within(dialog).findByText(/UPDATE users/)).toBeInTheDocument()
  const changes = [
    {
      op: 'update',
      original: { id: '1', name: 'ada' },
      values: { name: 'bob' },
    },
  ]
  expect(bodies).toEqual([{ changes, dry_run: true }])

  await user.click(screen.getByRole('button', { name: 'Apply 1 change' }))
  await user.click(await screen.findByRole('button', { name: rowEditEn.undo }))
  await waitFor(() => {
    expect(bodies.slice(1)).toEqual([
      { changes, confirm: 'main' },
      { changes: undo, confirm: 'main' },
    ])
  })
})

it('warns in the review when a delete cannot be undone', async () => {
  window.sessionStorage.setItem('lr.dbWrite.main', '0')
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            applied: false,
            statements: ['DELETE FROM users'],
            no_undo: true,
          }),
        ),
      ),
    ),
  )
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <Harness
          pending={[{ op: 'delete', original: { id: '1', name: 'ada' } }]}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  await userEvent.click(
    await screen.findByRole('button', { name: rowEditEn.review.open }),
  )
  expect(await screen.findByText(rowEditEn.review.noUndo)).toBeInTheDocument()
})
