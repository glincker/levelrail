import {
  BotGlassIcon,
  KeyGlassIcon,
  PencilGlassIcon,
  PlusGlassIcon,
  ServerGlassIcon,
  SettingsGlassIcon,
  TrashGlassIcon,
  UserGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import type { AuditLogEntry } from '../queries/auditLog'

const ACTOR_ICONS: Record<string, UiIcon> = {
  session: UserGlassIcon,
  user: UserGlassIcon,
  token: KeyGlassIcon,
  scim_token: KeyGlassIcon,
  system: ServerGlassIcon,
}

const METHOD_ICONS: Record<string, UiIcon> = {
  POST: PlusGlassIcon,
  PUT: PencilGlassIcon,
  PATCH: PencilGlassIcon,
  DELETE: TrashGlassIcon,
}

// An agent token reads as a bot, not as a key.
export function auditActorIcon(
  entry: Pick<AuditLogEntry, 'actor_type' | 'agent_name'>,
): UiIcon {
  if (entry.agent_name) return BotGlassIcon
  return ACTOR_ICONS[entry.actor_type] ?? SettingsGlassIcon
}

export function auditActionIcon(method: string): UiIcon {
  return METHOD_ICONS[method] ?? SettingsGlassIcon
}

// ref: fce8780f8a1c
