import { useSyncExternalStore } from 'react'
import { setDensity, type Density } from './density'
import {
  CONTENT_WIDTH_DEFAULT,
  CONTENT_WIDTH_MAX,
  CONTENT_WIDTH_MIN,
  CONTENT_WIDTH_STEP,
  setPageWidth,
  type PageWidth,
} from './pageWidth'
import { BASE_BACKGROUND, deriveAccent, normalizeHex } from './accentContrast'

// Local store behind one hook; it applies instantly at startup. Account sync
// (lib/appearanceSync) layers on top through subscribeAppearance.

export const DARK_BASES = ['soft', 'black', 'graphite', 'midnight'] as const
export const LIGHT_BASES = ['white', 'grey', 'paper', 'cool'] as const
// 'system' is the bundled Geist default; 'device' is the OS font.
export const FONTS = [
  'system',
  'device',
  'rounded',
  'serif',
  'mono',
  'readable',
] as const
export const TEXT_SIZE_MIN = 80
export const TEXT_SIZE_MAX = 140
export const TEXT_SIZE_STEP = 5
export const TEXT_SIZE_QUICK = [90, 100, 110] as const
export const MOTIONS = ['system', 'on', 'off'] as const
export const ACCENTS = [
  'teal',
  'indigo',
  'violet',
  'green',
  'amber',
  'rose',
] as const
export const ACCENT_CHOICES = [...ACCENTS, 'custom'] as const
export const GUTTERS = ['tight', 'normal', 'roomy'] as const
export const RADII = ['sharp', 'normal', 'soft'] as const
export const LOOKS = ['glass', 'restrained'] as const
export const BACKDROPS = ['branded', 'plain', 'horizon', 'bloom'] as const
export const CONTRASTS = ['system', 'on', 'off'] as const
export const LIST_KEYS = ['on', 'off'] as const
// 'system-mono' is the bundled Geist Mono default; 'device-mono' is the OS monospace.
export const CODE_FONTS = [
  'system-mono',
  'device-mono',
  'jetbrains',
  'fira',
  'menlo',
] as const
export const CODE_SIZE_MIN = 11
export const CODE_SIZE_MAX = 16
export const CODE_SIZE_DEFAULT = 13

export type DarkBase = (typeof DARK_BASES)[number]
export type LightBase = (typeof LIGHT_BASES)[number]
export type FontChoice = (typeof FONTS)[number]
export type TextSize = number
export type Accent = (typeof ACCENT_CHOICES)[number]
export type Motion = (typeof MOTIONS)[number]
export type Gutter = (typeof GUTTERS)[number]
export type Radius = (typeof RADII)[number]
export type Look = (typeof LOOKS)[number]
export type Backdrop = (typeof BACKDROPS)[number]
export type Contrast = (typeof CONTRASTS)[number]
export type ListKeys = (typeof LIST_KEYS)[number]
export type CodeFont = (typeof CODE_FONTS)[number]

export interface Appearance {
  darkBase: DarkBase
  lightBase: LightBase
  font: FontChoice
  textSize: TextSize
  gutter: Gutter
  accent: Accent
  /** Hex used when accent is custom; kept so switching away does not lose it. */
  accentCustom: string
  motion: Motion
  radius: Radius
  look: Look
  backdrop: Backdrop
  contrast: Contrast
  codeFont: CodeFont
  /** Code, log and terminal text size in px. */
  codeSize: number
  /** Content column max width in px, used when the page width is custom. */
  contentWidth: number
  /** Single key list shortcuts (j, k, x, /); WCAG 2.1.4 needs a way to turn them off. */
  listKeys: ListKeys
}

export const APPEARANCE_DEFAULTS: Appearance = {
  darkBase: 'soft',
  lightBase: 'white',
  font: 'system',
  textSize: 100,
  gutter: 'normal',
  accent: 'teal',
  accentCustom: '#0e7490',
  motion: 'system',
  radius: 'normal',
  look: 'glass',
  backdrop: 'branded',
  contrast: 'system',
  codeFont: 'system-mono',
  codeSize: CODE_SIZE_DEFAULT,
  contentWidth: CONTENT_WIDTH_DEFAULT,
  listKeys: 'on',
}

// Where the choice differs from the default, these mark the recommended pick.
export const APPEARANCE_RECOMMENDED = {
  darkBase: 'graphite',
  lightBase: 'grey',
  font: 'readable',
  textSize: 100,
  width: 'comfortable',
  gutter: 'normal',
  accent: 'teal',
  density: 'compact',
} as const

export const STORAGE_KEY = 'levelrail-appearance-v1'

const ATTRS: Record<keyof Appearance, string> = {
  darkBase: 'data-dark-base',
  lightBase: 'data-light-base',
  font: 'data-font',
  textSize: 'data-text-size',
  gutter: 'data-gutter',
  accent: 'data-accent',
  accentCustom: '',
  motion: 'data-motion',
  radius: 'data-radius',
  look: 'data-look',
  backdrop: 'data-backdrop',
  contrast: 'data-contrast',
  codeFont: 'data-code-font',
  codeSize: 'data-code-size',
  contentWidth: '',
  listKeys: '',
}

function pick<T extends string>(
  options: readonly T[],
  value: unknown,
  fallback: T,
): T {
  return options.find((o) => o === value) ?? fallback
}

/** clampTextSize accepts numbers or numeric strings (the old stored form) and snaps into range. */
export function clampTextSize(value: unknown): number {
  const n = typeof value === 'string' ? Number(value) : value
  if (typeof n !== 'number' || !Number.isFinite(n)) {
    return APPEARANCE_DEFAULTS.textSize
  }
  const snapped = Math.round(n / TEXT_SIZE_STEP) * TEXT_SIZE_STEP
  return Math.min(TEXT_SIZE_MAX, Math.max(TEXT_SIZE_MIN, snapped))
}

/** clampStepped snaps a number or numeric string to the step grid inside [min, max]. */
function clampStepped(
  value: unknown,
  min: number,
  max: number,
  step: number,
  fallback: number,
): number {
  const n =
    typeof value === 'string' && value.trim() !== '' ? Number(value) : value
  if (typeof n !== 'number' || !Number.isFinite(n)) return fallback
  const snapped = min + Math.round((n - min) / step) * step
  return Math.min(max, Math.max(min, snapped))
}

export function clampCodeSize(value: unknown): number {
  return clampStepped(value, CODE_SIZE_MIN, CODE_SIZE_MAX, 1, CODE_SIZE_DEFAULT)
}

export function clampContentWidth(value: unknown): number {
  return clampStepped(
    value,
    CONTENT_WIDTH_MIN,
    CONTENT_WIDTH_MAX,
    CONTENT_WIDTH_STEP,
    CONTENT_WIDTH_DEFAULT,
  )
}

/** parseAppearance falls back per field, so one bad stored value never drops the rest. */
export function parseAppearance(raw: string | null): Appearance {
  if (!raw) return { ...APPEARANCE_DEFAULTS }
  let data: Record<string, unknown> = {}
  try {
    const parsed: unknown = JSON.parse(raw)
    if (parsed && typeof parsed === 'object') {
      data = parsed as Record<string, unknown>
    }
  } catch {
    return { ...APPEARANCE_DEFAULTS }
  }
  const d = APPEARANCE_DEFAULTS
  return {
    darkBase: pick(DARK_BASES, data.darkBase, d.darkBase),
    lightBase: pick(LIGHT_BASES, data.lightBase, d.lightBase),
    font: pick(FONTS, data.font, d.font),
    textSize: clampTextSize(data.textSize),
    gutter: pick(GUTTERS, data.gutter, d.gutter),
    accent: pick(ACCENT_CHOICES, data.accent, d.accent),
    accentCustom:
      typeof data.accentCustom === 'string'
        ? (normalizeHex(data.accentCustom) ?? d.accentCustom)
        : d.accentCustom,
    motion: pick(MOTIONS, data.motion, d.motion),
    radius: pick(RADII, data.radius, d.radius),
    look: pick(LOOKS, data.look, d.look),
    backdrop: pick(BACKDROPS, data.backdrop, d.backdrop),
    contrast: pick(CONTRASTS, data.contrast, d.contrast),
    codeFont: pick(CODE_FONTS, data.codeFont, d.codeFont),
    codeSize: clampCodeSize(data.codeSize),
    contentWidth: clampContentWidth(data.contentWidth),
    listKeys: pick(LIST_KEYS, data.listKeys, d.listKeys),
  }
}

function read(): Appearance {
  try {
    return parseAppearance(localStorage.getItem(STORAGE_KEY))
  } catch {
    return { ...APPEARANCE_DEFAULTS }
  }
}

/** applyAppearance stamps data attributes on <html>; defaults clear them so the stock theme stays untouched. */
export function applyAppearance(value: Appearance) {
  if (typeof document === 'undefined') return
  const root = document.documentElement
  for (const key of Object.keys(ATTRS) as (keyof Appearance)[]) {
    const attr = ATTRS[key]
    if (!attr) continue
    if (value[key] === APPEARANCE_DEFAULTS[key]) root.removeAttribute(attr)
    else root.setAttribute(attr, String(value[key]))
  }
  // Arbitrary text sizes and custom accents travel as CSS variables, never inline styles.
  const style = root.style
  if (value.textSize === APPEARANCE_DEFAULTS.textSize) {
    style.removeProperty('--glinr-text-scale')
  } else {
    style.setProperty('--glinr-text-scale', String(value.textSize))
  }
  if (value.codeSize === APPEARANCE_DEFAULTS.codeSize) {
    style.removeProperty('--code-size')
  } else {
    style.setProperty('--code-size', `${value.codeSize}px`)
  }
  if (value.contentWidth === APPEARANCE_DEFAULTS.contentWidth) {
    style.removeProperty('--glinr-custom-width')
  } else {
    style.setProperty('--glinr-custom-width', `${value.contentWidth}px`)
  }
  if (value.accent === 'custom') {
    const derived = customAccent(value)
    style.setProperty('--glinr-accent-light', derived.light)
    style.setProperty('--glinr-accent-dark', derived.dark)
  } else {
    style.removeProperty('--glinr-accent-light')
    style.removeProperty('--glinr-accent-dark')
  }
}

/** customAccent derives readable light and dark variants against the chosen bases. */
export function customAccent(value: Appearance) {
  return deriveAccent(
    value.accentCustom,
    BASE_BACKGROUND[value.lightBase] ?? [1, 0, 0],
    BASE_BACKGROUND[value.darkBase] ?? [0.145, 0, 0],
  )
}

const listeners = new Set<() => void>()
let current: Appearance = read()
applyAppearance(current)

export function getAppearance(): Appearance {
  return current
}

export function setAppearance(patch: Partial<Appearance>) {
  current = { ...current, ...patch }
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(current))
  } catch {
    // Storage can be blocked; the in-memory choice still applies this session.
  }
  applyAppearance(current)
  listeners.forEach((l) => l())
}

export const PRESETS = [
  'default',
  'focusDark',
  'oled',
  'paper',
  'midnight',
  'forest',
  'daylight',
] as const
export type PresetId = (typeof PRESETS)[number]

export interface Preset {
  appearance: Appearance
  width: PageWidth
  density: Density
  /** Color mode to switch to so the chosen base is the one on screen. */
  theme?: 'light' | 'dark' | 'oled'
}

const D = APPEARANCE_DEFAULTS

export const PRESET_VALUES: Record<PresetId, Preset> = {
  default: { appearance: D, width: 'comfortable', density: 'compact' },
  focusDark: {
    appearance: { ...D, darkBase: 'graphite', gutter: 'roomy' },
    width: 'comfortable',
    density: 'comfortable',
    theme: 'dark',
  },
  oled: {
    appearance: { ...D, darkBase: 'black' },
    width: 'wide',
    density: 'compact',
    theme: 'oled',
  },
  paper: {
    appearance: { ...D, lightBase: 'paper', font: 'readable', gutter: 'roomy' },
    width: 'compact',
    density: 'comfortable',
    theme: 'light',
  },
  midnight: {
    appearance: { ...D, darkBase: 'midnight', accent: 'violet' },
    width: 'comfortable',
    density: 'compact',
    theme: 'dark',
  },
  forest: {
    appearance: {
      ...D,
      darkBase: 'graphite',
      accent: 'green',
      look: 'restrained',
    },
    width: 'comfortable',
    density: 'compact',
    theme: 'dark',
  },
  daylight: {
    appearance: { ...D, lightBase: 'cool', accent: 'indigo' },
    width: 'comfortable',
    density: 'compact',
    theme: 'light',
  },
}

/** applyPreset sets every appearance option at once and returns the preset so the caller can switch theme. */
export function applyPreset(id: PresetId): Preset {
  const preset = PRESET_VALUES[id]
  setAppearance(preset.appearance)
  setPageWidth(preset.width)
  setDensity(preset.density)
  return preset
}

export function resetAppearance() {
  applyPreset('default')
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

export { subscribe as subscribeAppearance }

export function useAppearance(): Appearance {
  return useSyncExternalStore(subscribe, getAppearance, getAppearance)
}
