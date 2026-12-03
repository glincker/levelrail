import { useTranslation } from 'react-i18next'
import { usageCount, type SharedKeyUsage } from '../../queries/sharedEnvUsage'

// One line naming the apps that inherit a shared key.
export function SharedEnvUsedBy({ usage }: { usage?: SharedKeyUsage }) {
  if (!usage) return null
  return <UsedByText usage={usage} />
}

function UsedByText({ usage }: { usage: SharedKeyUsage }) {
  const { t } = useTranslation('environments')
  if (usageCount(usage) === 0) {
    return (
      <span className="text-xs text-muted-foreground">
        {t('sharedUsage.unused')}
      </span>
    )
  }
  const parts = [...usage.apps]
  if (usage.hidden_apps > 0) {
    parts.push(t('sharedUsage.hidden', { count: usage.hidden_apps }))
  }
  return (
    <span className="text-xs break-words text-muted-foreground">
      {t('sharedUsage.usedBy', { apps: parts.join(', ') })}
    </span>
  )
}

// ref: af56fd031888
