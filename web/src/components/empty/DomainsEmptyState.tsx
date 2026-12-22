import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon, PlusGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { GuidedEmptyState } from './GuidedEmptyState'

export const DOMAINS_CLI_ARGS = 'domains add web app.example.com'

/** DomainsEmptyState guides a truly empty domains list to its first domain. */
export function DomainsEmptyState({
  total,
  onAdd,
}: {
  total: number
  onAdd: () => void
}) {
  const { t } = useTranslation('statePlaceholders')
  return (
    <GuidedEmptyState
      total={total}
      icon={<GlobeGlassIcon size="1.4em" />}
      title={t('guided.domains.title')}
      description={t('guided.domains.body')}
      cliArgs={DOMAINS_CLI_ARGS}
      helpPath="/domains-and-ingress"
      action={
        <Button size="sm" variant="link" onClick={onAdd}>
          <PlusGlassIcon size="1.4em" aria-hidden="true" />
          {t('guided.domains.action')}
        </Button>
      }
    />
  )
}

// ref: 8ca19b9da7f5
