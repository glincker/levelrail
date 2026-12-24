import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, expect, it, vi } from 'vitest'
import '../i18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { BackupHistoryRecord } from '../types/backupHistory'
import { VolumeCloneRestoreDialog } from './VolumeCloneRestoreDialog'

afterEach(() => {
  vi.unstubAllGlobals()
})

it('starts with a name the app can mount and says which prefix it needs', async () => {
  const bodies: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) => {
      if (typeof init?.body === 'string') bodies.push(init.body)
      return Promise.resolve(
        new Response(JSON.stringify({ id: 'vcr_1', new_volume_name: 'x' }), {
          status: 202,
        }),
      )
    }),
  )
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <VolumeCloneRestoreDialog
        appName="web"
        volumeName="data"
        backup={{ id: 'bkh_1' } as BackupHistoryRecord}
      />
    </QueryClientProvider>,
  )
  fireEvent.click(
    await screen.findByRole('button', { name: 'Restore as new volume' }),
  )
  const dialog = within(await screen.findByRole('dialog'))
  const name = dialog.getByLabelText<HTMLInputElement>(/New volume name/).value
  expect(name).toMatch(/^app-web-data-r[0-9a-f]{6}$/)
  expect(
    await dialog.findByText(/Keep the app-web- prefix/),
  ).toBeInTheDocument()
  fireEvent.click(dialog.getByRole('button', { name: 'Restore as new volume' }))
  await waitFor(() => {
    expect(JSON.parse(bodies[0] ?? '{}')).toEqual({
      backup_id: 'bkh_1',
      new_volume_name: name,
    })
  })
})
