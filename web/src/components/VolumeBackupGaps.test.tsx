import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import '../i18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { VolumeBackupScheduleForm } from './VolumeBackupScheduleForm'
import { VolumeCloneRestoreHistoryTable } from './VolumeCloneRestoreHistoryTable'

afterEach(() => {
  vi.unstubAllGlobals()
})

const json = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }))

const targets = [{ id: 't1', name: 'offsite', provider: 's3' }]

function show(node: ReactNode) {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      {node}
    </QueryClientProvider>,
  )
}

it('says why restores into new volumes could not load', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => json({ error: 'store is locked' }, 500)),
  )
  show(<VolumeCloneRestoreHistoryTable appName="web" volumeName="data" />)
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Could not load restores into new volumes: store is locked',
  )
})

it('does not show an unread schedule as no schedule', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      if (url.includes('backup-schedule')) {
        return json({ error: 'store is locked' }, 500)
      }
      return json(url.includes('backup-targets') ? targets : {})
    }),
  )
  show(<VolumeBackupScheduleForm appName="web" volumeName="data" />)
  expect(await screen.findByRole('alert')).toHaveTextContent(
    'Could not load the backup schedule: store is locked',
  )
  expect(screen.queryByText(/No recurring backup/)).not.toBeInTheDocument()
})

it('says when the volume schedule runs next', async () => {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      if (url.includes('backup-schedule')) {
        return json({ target_id: 't1', schedule: '0 2 * * *', retain: 7 })
      }
      if (url.includes('backups/coverage')) {
        return json({
          resources: [
            {
              kind: 'volume',
              app_name: 'web',
              name: 'data',
              next_run: '2027-01-02T02:00:00Z',
            },
          ],
        })
      }
      return json(url.includes('backup-targets') ? targets : {})
    }),
  )
  show(<VolumeBackupScheduleForm appName="web" volumeName="data" />)
  expect(await screen.findByText(/Next run .*2027/)).toBeInTheDocument()
})
