import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { VolumeDeleteDialog } from './VolumesPanel'
import type { SystemVolume } from '@/queries/systemVolumes'

vi.mock('@/i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (key: string) => key,
}))

// Covered in VolumeUsers.test.tsx; here it would need a router and its own fetch.
vi.mock('./VolumeUsers', () => ({
  VolumeUsers: (p: { volume: SystemVolume }) => <p>{p.volume.used_by}</p>,
}))

const owned: SystemVolume = {
  name: 'web-data',
  owner: 'web',
  used_by: ['web'],
  mounted: false,
}

function setup(volume: SystemVolume) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <VolumeDeleteDialog volume={volume} onClose={vi.fn()} />
    </QueryClientProvider>,
  )
}

afterEach(() => vi.unstubAllGlobals())

describe('VolumeDeleteDialog', () => {
  it('needs the typed name before deleting an owned volume, then sends force and confirm', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValue(new Response(null, { status: 204 }))
    vi.stubGlobal('fetch', fetchMock)
    setup(owned)

    const confirm = screen.getByRole('button', { name: 'volumes.delete' })
    expect(confirm).toBeDisabled()
    await userEvent.type(screen.getByRole('textbox'), 'web-data')
    expect(confirm).toBeEnabled()
    await userEvent.click(confirm)

    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1))
    expect(fetchMock.mock.calls[0]?.[0]).toBe(
      '/api/v1/system/volumes/web-data?force=true&confirm=web-data',
    )
  })
})
