// Text for warnings the server returns after saving env values.
import type { TFunction } from 'i18next'
import type { EnvWarning } from '../queries/appPreviewEnv'

/** envWarningText localizes the known hint codes; other codes keep the server message. */
export function envWarningText(
  t: TFunction<'envEditor'>,
  warning: EnvWarning,
): string {
  switch (warning.code) {
    case 'loopback_host': {
      // Only the server knows the linked database hosts.
      const prefix = `${warning.key}: `
      const message = warning.message.startsWith(prefix)
        ? warning.message.slice(prefix.length)
        : warning.message
      return t('warning.loopback_host', {
        message,
        interpolation: { escapeValue: false },
      })
    }
    case 'placeholder':
      return t('warning.placeholder')
    case 'quoted':
      return t('warning.quoted')
    case 'url_unencoded':
      return t('warning.url_unencoded')
    default:
      return warning.message
  }
}

// ref: f1323b9813b1
