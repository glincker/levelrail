import { afterEach, describe, expect, it, vi } from 'vitest'
import { HeldError } from '../lib/heldAction'
import { deleteApp } from './apps'
import { deployCompose } from './compose'
import { deployServiceTemplateNow } from './serviceTemplates'

function respond(body: unknown) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify(body), { status: 202 })),
    ),
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('parked actions', () => {
  it('rejects a held compose or template deploy', async () => {
    respond({ held: true, approval_id: 'a1', status: 'held' })
    await expect(deployCompose('web', 'services: {}')).rejects.toThrow(
      HeldError,
    )
    respond({ held: true, approval_id: 'a1', status: 'held' })
    await expect(deployServiceTemplateNow('ghost')).rejects.toThrow(HeldError)
  })

  it('reports a parked delete apart from a pending teardown', async () => {
    respond({ pending_approval: { id: 'a1' } })
    await expect(deleteApp('web')).resolves.toMatchObject({
      pendingApproval: true,
      teardownPending: false,
    })
    respond({ error: 'node offline' })
    await expect(deleteApp('web')).resolves.toMatchObject({
      teardownPending: true,
    })
  })
})
