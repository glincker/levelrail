import { afterEach, describe, expect, it, vi } from 'vitest'
import { triggerVolumeBackup } from '../queries/volumeBackupHistory'

describe('triggerVolumeBackup', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('sends include_excluded when asked', async () => {
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(new Response(JSON.stringify({ id: 'b1' }))),
    )
    vi.stubGlobal('fetch', fetchMock)
    await triggerVolumeBackup('web', 'data', {
      target_id: 't1',
      include_excluded: true,
    })
    expect(fetchMock.mock.calls[0]?.[1]?.body).toContain(
      '"include_excluded":true',
    )
  })
})
