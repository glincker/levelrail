import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { addressText, type AddressFinding } from '../../queries/appAddresses'

/** useFindingText turns a finding into one translated sentence. */
export function useFindingText() {
  const t = useUntypedNamespaceT('appAddresses')
  return {
    problem: (f: AddressFinding): string => {
      const params = {
        app: f.app,
        key: f.key,
        target: f.target ?? '',
        address: addressText(f.current),
      }
      const text = t(`problems.${f.kind}`, params)
      return f.kind !== 'not_connected' && f.problems.includes('not_connected')
        ? `${text} ${t('alsoNotConnected', params)}`
        : text
    },
    noFix: (reason: string | undefined): string =>
      t(`noFix.${reason ?? 'no_target'}`),
  }
}

// ref: c4d5a2dabb6c
