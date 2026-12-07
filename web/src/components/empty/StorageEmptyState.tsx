import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { DatabaseGlassIcon, PlusGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { GuidedEmptyState } from './GuidedEmptyState'

export const STORAGE_CLI_ARGS = 'images list'

/** StorageEmptyState guides a truly empty storage inventory to its first deploy. */
export function StorageEmptyState({ total }: { total: number }) {
  const { t } = useTranslation('statePlaceholders')
  return (
    <GuidedEmptyState
      total={total}
      icon={<DatabaseGlassIcon size="1.4em" />}
      title={t('guided.storage.title')}
      description={t('guided.storage.body')}
      cliArgs={STORAGE_CLI_ARGS}
      action={
        <Button size="sm" render={<Link to="/apps/new" />} nativeButton={false}>
          <PlusGlassIcon size="1.4em" aria-hidden="true" />
          {t('guided.storage.action')}
        </Button>
      }
    />
  )
}

// ref: 7b2f8a3fdbf4
