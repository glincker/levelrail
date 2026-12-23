import { describe, expect, it } from 'vitest'
import { redeployPulls } from './redeployPulls'

describe('redeployPulls', () => {
  it('pulls only for a pinned image on a moving or missing tag', () => {
    expect(redeployPulls('nginx:latest@sha256:a')).toBe(true)
    expect(redeployPulls('registry:5000/web@sha256:a')).toBe(true)
    expect(redeployPulls('postgres:16-alpine@sha256:a')).toBe(false)
    expect(redeployPulls('web:v1.4.2@sha256:a')).toBe(false)
    expect(redeployPulls('levelrail/web:abc123')).toBe(false)
  })
})
