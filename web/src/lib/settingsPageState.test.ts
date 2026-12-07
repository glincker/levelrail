import { describe, expect, it } from 'vitest'
import {
  showHeartbeat,
  showRegistryExtras,
  showRevokedTokens,
} from './settingsPageState'

describe('settings page state rules', () => {
  it('shows revoked tokens and heartbeat only with something to act on', () => {
    expect(showRevokedTokens(0)).toBe(false)
    expect(showRevokedTokens(2)).toBe(true)
    expect(showHeartbeat(0)).toBe(false)
    expect(showHeartbeat(1)).toBe(true)
  })
  it('shows registry extras on any signal and never while loading', () => {
    const base = {
      loading: false,
      credentialCount: 0,
      builtInEnabled: false,
      packageRegistryCount: 0,
    }
    expect(showRegistryExtras(base)).toBe(false)
    expect(showRegistryExtras({ ...base, credentialCount: 1 })).toBe(true)
    expect(showRegistryExtras({ ...base, builtInEnabled: true })).toBe(true)
    expect(showRegistryExtras({ ...base, packageRegistryCount: 1 })).toBe(true)
    expect(
      showRegistryExtras({ ...base, loading: true, credentialCount: 1 }),
    ).toBe(false)
  })
})
