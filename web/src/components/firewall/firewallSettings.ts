import type { FwSettings, FwSettingsInput } from '../../queries/firewallEdge'

/** The settings every save must carry; the server keeps the ones left out. */
export function settingsInput(s: FwSettings): FwSettingsInput {
  return {
    bot_mode: s.bot_mode,
    ai_bot_mode: s.ai_bot_mode,
    ai_bot_agents: s.ai_bot_agents,
    bans_enabled: s.bans_enabled,
  }
}
