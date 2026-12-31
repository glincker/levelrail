import i18n from 'i18next'
import { afterEach, expect, it, vi } from 'vitest'
import { ApiError } from '../lib/apiError'
import { dropErrorKey } from '../lib/dropError'
import { publishDroppedSite } from './dropDeploy'

vi.mock('../lib/xhrUpload', () => ({
  xhrUpload: () => Promise.reject(new ApiError(409, 'upload refused')),
}))

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

function publish(deleteResponse: () => Response) {
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'DELETE'
          ? deleteResponse()
          : Response.json({ name: 'site' }, { status: 201 }),
      ),
    ),
  )
  vi.spyOn(i18n, 't').mockImplementation(
    ((key: string, opts: { name: string }) =>
      `${key} ${opts.name}`) as typeof i18n.t,
  )
  return publishDroppedSite({
    appName: 'site',
    create: true,
    zip: new Blob(['x']),
    onStage: () => undefined,
    onProgress: () => undefined,
  }).catch((err: unknown) => err)
}

it('says the created app stays when its cleanup waits for approval', async () => {
  const err = await publish(() =>
    Response.json({ pending_approval: { id: 'a1' } }, { status: 202 }),
  )
  expect(dropErrorKey(err)).toEqual({
    key: 'drop.errors.generic',
    detail: 'upload refused common:deleteApp.heldTitle site',
  })
})

it('keeps the upload error when the created app was removed', async () => {
  const err = await publish(() => new Response(null, { status: 204 }))
  expect(err).toMatchObject({ status: 409, message: 'upload refused' })
  expect(dropErrorKey(err).key).toBe('drop.errors.nameTaken')
})
