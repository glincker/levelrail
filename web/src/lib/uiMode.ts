import { NAV_PREFS_STORAGE_KEY } from './navConfig'
import { parseNavPrefs } from './navPrefs'
import type { SetupGuide, SetupGuideStepId } from './setupGuide'

export const UI_MODE_KEY = 'ui.mode'
export const UI_MODE_USER_STORAGE_KEY = 'shell.mode.user'
export const UI_MODE_DISMISSED_STORAGE_KEY = 'shell.mode.dismissed'

export const UI_MODES = [
  'laptop',
  'homelab',
  'vps-single',
  'vps-multi',
  'team-k8s',
  'iac',
] as const
export type UiMode = (typeof UI_MODES)[number]

export interface ModePreset {
  /** Pack id from internal/dashboards/packs. */
  pack: string
  /** Nav groups hidden by default. Hiding only changes the default view, never access. */
  hiddenGroups: string[]
  /** First-run checklist steps, in order. */
  checklist: SetupGuideStepId[]
  /** Runtime setting defaults, applied only where no value is stored. */
  settings: Record<string, string>
}

// Low-resource defaults for small single-host modes, applied only where unset.
const LOW_RESOURCE_SETTINGS: Record<string, string> = {
  'footprint.memlimit_percent': '75',
  'footprint.gc_percent': '40',
  'build.max_parallel': '1',
  'containers.log_max_size_mb': '10',
  'containers.log_max_files': '3',
}

// Never add a setting that weakens security here; the test guards the prefix.
export const MODE_PRESETS: Record<UiMode, ModePreset> = {
  laptop: {
    pack: 'app-health',
    hiddenGroups: ['traffic'],
    checklist: ['first_app', 'notifications'],
    settings: { ...LOW_RESOURCE_SETTINGS },
  },
  homelab: {
    pack: 'fleet-overview',
    hiddenGroups: [],
    checklist: ['first_app', 'first_backup', 'notifications'],
    settings: {},
  },
  'vps-single': {
    pack: 'app-health',
    hiddenGroups: ['platform'],
    checklist: ['first_app', 'app_domain', 'first_backup', 'notifications'],
    settings: { ...LOW_RESOURCE_SETTINGS },
  },
  'vps-multi': {
    pack: 'fleet-overview',
    hiddenGroups: [],
    checklist: ['first_app', 'app_domain', 'first_backup', 'notifications'],
    settings: {},
  },
  'team-k8s': {
    pack: 'kubernetes',
    hiddenGroups: [],
    checklist: ['first_app', 'app_domain', 'notifications'],
    settings: {},
  },
  iac: {
    pack: 'fleet-overview',
    hiddenGroups: ['build'],
    checklist: ['first_app', 'first_backup', 'notifications'],
    settings: {},
  },
}

// Steps that only make sense for an instance reachable from the internet.
export const MODE_SKIPPED_STEPS: Partial<
  Record<UiMode, readonly SetupGuideStepId[]>
> = {
  laptop: ['public_address', 'app_domain', 'dns', 'tls'],
}

/** The guide without the next steps that do not fit the mode. */
export function fitGuide(
  guide: SetupGuide | undefined,
  mode: UiMode | null,
): SetupGuide | undefined {
  const skip = mode ? MODE_SKIPPED_STEPS[mode] : undefined
  if (!guide || !skip) return guide
  return {
    ...guide,
    steps: guide.steps
      .filter((s) => !skip.includes(s.id))
      .map((s) =>
        s.blocked_by
          ? { ...s, blocked_by: s.blocked_by.filter((b) => !skip.includes(b)) }
          : s,
      ),
    next_step:
      guide.next_step && skip.includes(guide.next_step)
        ? undefined
        : guide.next_step,
  }
}

// Everything the mode picker reads, so the shell asks for them in one request.
export const UI_MODE_SETTING_KEYS: readonly string[] = [
  UI_MODE_KEY,
  ...Object.values(MODE_PRESETS).flatMap((p) => Object.keys(p.settings)),
]

export function isUiMode(v: unknown): v is UiMode {
  return typeof v === 'string' && (UI_MODES as readonly string[]).includes(v)
}

/** The per-user override wins over the instance mode; null means no mode chosen. */
export function effectiveMode(
  instance: unknown,
  user: string | null,
): UiMode | null {
  if (isUiMode(user)) return user
  return isUiMode(instance) ? instance : null
}

/** Settings from the preset that have no stored value yet; stored values always win. */
export function settingsToApply(
  mode: UiMode,
  sources: Record<string, string | undefined>,
): Record<string, string> {
  const out: Record<string, string> = {}
  for (const [key, value] of Object.entries(MODE_PRESETS[mode].settings)) {
    const src = sources[key]
    if (src === undefined || src === 'default') out[key] = value
  }
  return out
}

/** Nav groups to hide, or null when the user already customized the sidebar. */
export function navDefaultsToApply(
  mode: UiMode,
  rawPrefs: string | null,
): string[] | null {
  if (rawPrefs !== null) {
    const p = parseNavPrefs(rawPrefs)
    if (p.hiddenGroups.length > 0 || p.hiddenItems.length > 0) return null
  }
  return MODE_PRESETS[mode].hiddenGroups
}

export interface ModeDiff {
  pack: string
  hiddenGroups: string[] | null
  settings: Record<string, string>
  checklist: SetupGuideStepId[]
}

export function modeDiff(
  mode: UiMode,
  rawPrefs: string | null,
  sources: Record<string, string | undefined>,
): ModeDiff {
  const p = MODE_PRESETS[mode]
  return {
    pack: p.pack,
    hiddenGroups: navDefaultsToApply(mode, rawPrefs),
    settings: settingsToApply(mode, sources),
    checklist: p.checklist,
  }
}

export function storedNavRaw(): string | null {
  try {
    return window.localStorage.getItem(NAV_PREFS_STORAGE_KEY)
  } catch {
    return null
  }
}

export function readLocal(key: string): string | null {
  try {
    return window.localStorage.getItem(key)
  } catch {
    return null
  }
}

export function writeLocal(key: string, value: string | null) {
  try {
    if (value === null) window.localStorage.removeItem(key)
    else window.localStorage.setItem(key, value)
  } catch {
    // Storage unavailable: the choice lasts for this session only.
  }
}
