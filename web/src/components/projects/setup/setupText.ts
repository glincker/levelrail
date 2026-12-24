import type { UntypedT } from '@/i18n/untypedNamespaceT'
import type {
  FieldGroup,
  SetupItem,
  SetupValue,
} from '../../../lib/projectSetup'
import { sanitizeTerminalText } from '../../../lib/terminalSanitize'

export const clean = (text: string): string => sanitizeTerminalText(text)

// A stored quota of 0 inherits the instance default; elsewhere 0 is no limit.
export function fieldText(t: UntypedT, group: FieldGroup, n: number): string {
  if (n !== 0) return String(n)
  return group === 'quota' ? t('value.unset') : t('value.unlimited')
}

export function valueText(t: UntypedT, v: SetupValue): string {
  switch (v.type) {
    case 'limit':
      return v.n === 0 ? t('value.unlimited') : String(v.n)
    case 'word':
      return t(`value.${v.word}`)
    case 'retention':
      return t('value.retention', {
        runs: v.runs === 0 ? t('value.unlimited') : v.runs,
        days: v.days === 0 ? t('value.unlimited') : v.days,
      })
    case 'name':
      return clean(v.name)
    case 'fields':
      return Object.entries(v.values)
        .map(([f, n]) => `${t(`setting.${f}`)} ${fieldText(t, v.group, n)}`)
        .join(', ')
  }
}

export function settingText(t: UntypedT, item: SetupItem): string {
  const name = t(`setting.${item.setting}`)
  return item.environment
    ? t('setting.inEnvironment', {
        environment: clean(item.environment),
        setting: name,
      })
    : name
}

export const whyKey = (item: SetupItem): string => `why.${item.setting}`

// ref: 6b7942429cae
