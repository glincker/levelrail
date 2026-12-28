import { useTranslation } from 'react-i18next'
import { formatBytes } from '../../lib/format'
import { useDeployImageSize } from '../../queries/deployReceipt'

export function DeployImageSizeLine({
  appName,
  deployId,
}: {
  appName: string
  deployId: string
}) {
  const { t } = useTranslation('deployDetail')
  const { data: size } = useDeployImageSize(appName, deployId)
  if (!size) return null

  const to = formatBytes(size.bytes)
  const from = formatBytes(size.previous_bytes)
  let text: string
  if (size.state === 'compared') {
    const delta = size.delta_bytes ?? 0
    const key = delta > 0 ? 'grew' : delta < 0 ? 'shrank' : 'same'
    text = t(`imageSize.${key}`, { from, to })
  } else if (size.state === 'first') {
    text = t('imageSize.first', { to })
  } else if (size.bytes) {
    text = t('imageSize.previousUnknown', { to })
  } else {
    text = t('imageSize.unknown')
  }

  return (
    <p
      className={
        size.grew
          ? 'text-sm font-medium text-destructive'
          : 'text-sm text-muted-foreground'
      }
    >
      {text}
      {size.grew
        ? ` ${t('imageSize.overLimit', { percent: size.warn_percent })}`
        : null}
    </p>
  )
}

// ref: d333f6c6d913
