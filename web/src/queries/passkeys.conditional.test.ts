import { afterEach, describe, expect, it, vi } from 'vitest'
import { conditionalCreatePasskey } from './passkeys'

function stubBrowser(conditionalCreate: boolean) {
  const create = vi.fn(() => Promise.reject(new Error('declined')))
  class FakeCredential {
    static getClientCapabilities = () => Promise.resolve({ conditionalCreate })
    static parseCreationOptionsFromJSON = (o: object) => o
  }
  vi.stubGlobal('PublicKeyCredential', FakeCredential)
  vi.stubGlobal('navigator', { credentials: { create } })
  const fetchMock = vi.fn(() =>
    Promise.resolve(
      new Response('{"session_id":"s","options":{"publicKey":{}}}'),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return { create, fetchMock }
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('conditionalCreatePasskey', () => {
  it('asks with conditional mediation and stays quiet when declined', async () => {
    const { create } = stubBrowser(true)
    await expect(conditionalCreatePasskey()).resolves.toBeUndefined()
    expect(create).toHaveBeenCalledWith(
      expect.objectContaining({ mediation: 'conditional' }),
    )
  })

  it('does nothing without the capability', async () => {
    const { create, fetchMock } = stubBrowser(false)
    await conditionalCreatePasskey()
    expect(fetchMock).not.toHaveBeenCalled()
    expect(create).not.toHaveBeenCalled()
  })
})
