import { describe, expect, it, vi } from 'vitest'
import { PREVIEW_SCENES, previewScene } from './onboardingPreview'
import { createPreviewFetch } from './onboardingPreviewFetch'

describe('onboarding preview', () => {
  it('opens only for its own address and clamps the step', () => {
    expect(previewScene('')).toBeNull()
    expect(previewScene('?preview=other&step=2')).toBeNull()
    expect(previewScene('?preview=onboarding')).toBe(0)
    expect(previewScene('?preview=onboarding&step=2')).toBe(1)
    expect(previewScene('?preview=onboarding&step=999')).toBe(
      PREVIEW_SCENES.length - 1,
    )
  })

  it('never sends an API call to a server', async () => {
    const base = vi.fn<typeof fetch>()
    const scene = PREVIEW_SCENES[0]
    if (!scene) throw new Error('no scenes')
    const send = createPreviewFetch(scene, base)
    await send('/api/v1/me/onboarding', {
      method: 'PUT',
      body: '{"state":"completed"}',
    })
    await send('/api/v1/auth/register', { method: 'POST', body: '{}' })
    await send('/api/v1/unknown-read')
    expect(base).not.toHaveBeenCalled()
  })
  it('remembers what a step saves and never returns the secret', async () => {
    const scene = PREVIEW_SCENES[0]
    if (!scene) throw new Error('no scenes')
    const send = createPreviewFetch(scene, vi.fn<typeof fetch>())
    await send('/api/v1/settings/email/providers', {
      method: 'POST',
      body: '{"backend":"resend","resend_api_key":"typed-value"}',
    })
    const list = await send('/api/v1/settings/email/providers')
    const text = await list.text()
    expect(text).toContain('"resend_api_key_set":true')
    expect(text).not.toContain('typed-value')
  })
})
