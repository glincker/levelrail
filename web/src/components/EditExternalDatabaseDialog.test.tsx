import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { EditExternalDatabaseDialog } from './EditExternalDatabaseDialog'
import en from '../locales/en/databases.json'
import type { ExternalDatabase } from '../types/externalDatabase'
import { writes } from '@/test/confirmGate'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

afterEach(() => vi.unstubAllGlobals())

const db: ExternalDatabase = {
  name: 'crm',
  engine: 'postgres',
  host: 'db.example.com',
  port: 5432,
  username: 'app',
  tls_mode: 'require',
  has_password: true,
  external: true,
}

describe('EditExternalDatabaseDialog', () => {
  it('saves only a tested connection, with the password typed again', async () => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >(() =>
      Promise.resolve(
        new Response(JSON.stringify({ status: 'reachable', latency_ms: 3 })),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const sent = writes(fetchMock)
    renderWithQueryI18n(<EditExternalDatabaseDialog db={db} />)

    await userEvent.click(
      screen.getByRole('button', { name: en.external.edit.trigger }),
    )
    const dialog = within(await screen.findByRole('dialog'))
    const password = dialog.getByLabelText(en.external.connect.fields.password)
    const test = dialog.getByRole('button', {
      name: en.external.connect.test.button,
    })
    const save = dialog.getByRole('button', { name: en.external.edit.save })
    expect(password).toHaveValue('')
    expect(test).toBeDisabled()
    expect(save).toBeDisabled()

    await userEvent.type(password, 'secret')
    expect(save).toBeDisabled()
    expect(sent()).toEqual([])

    await userEvent.click(test)
    await waitFor(() => {
      expect(save).toBeEnabled()
    })
    expect(sent()).toEqual(['POST /api/v1/external-databases/test'])

    // An edit after the test needs a new test before it can be saved.
    await userEvent.type(password, '2')
    expect(save).toBeDisabled()
    await userEvent.click(test)
    await waitFor(() => {
      expect(save).toBeEnabled()
    })
    await userEvent.click(save)
    await waitFor(() => {
      expect(sent()).toContain('PUT /api/v1/external-databases/crm')
    })
  })
})
