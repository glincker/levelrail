import { formatDateTime } from '@/lib/formatDate'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { SnowflakeGlassIcon } from '@thesvg/ui-react'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { EmptyState } from '@/components/ui/empty-state'
import { TableSkeleton } from '@/components/ui/table-skeleton'
import { useAbilities } from '@/hooks/useAbilities'
import { useIsRoot } from '../../hooks/useIsRoot'
import { PageTemplate } from '../shell/PageTemplate'
import { useActiveFreeze, useDeployFreezes } from '../../queries/deployFreezes'
import { FreezeDialog } from './FreezeDialog'
import { FreezeRow } from './FreezeRow'
import { GlobalWindowsCard } from './GlobalWindowsCard'

export function DeployFreezesPage() {
  const { t } = useTranslation('deployFreezes')
  const { can } = useAbilities()
  const isRoot = useIsRoot()
  const canWrite = can('write') && isRoot
  const list = useDeployFreezes()
  const active = useActiveFreeze()
  const [creating, setCreating] = useState(false)
  const freezes = list.data ?? []

  return (
    <PageTemplate
      icon={<SnowflakeGlassIcon className="size-6" />}
      title={t('title')}
      description={t('description')}
      actions={
        canWrite ? (
          <Button type="button" onClick={() => setCreating(true)}>
            {t('newFreeze')}
          </Button>
        ) : undefined
      }
    >
      {active.data?.frozen ? (
        <Banner
          variant="warning"
          title={t('activeTitle', { name: active.data.freeze?.name ?? '' })}
        >
          {active.data.until
            ? t('activeUntil', {
                until: formatDateTime(active.data.until),
              })
            : null}{' '}
          {active.data.freeze?.reason ?? ''}
        </Banner>
      ) : null}
      {list.isPending ? (
        <TableSkeleton columnCount={3} />
      ) : list.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {list.error.message}
        </p>
      ) : freezes.length === 0 ? (
        <EmptyState
          icon={<SnowflakeGlassIcon className="size-6" />}
          title={t('emptyTitle')}
          description={t('emptyBody')}
          action={
            canWrite ? (
              <Button type="button" onClick={() => setCreating(true)}>
                {t('newFreeze')}
              </Button>
            ) : null
          }
        />
      ) : (
        <ul className="grid gap-2">
          {freezes.map((f) => (
            <FreezeRow key={f.id} freeze={f} canWrite={canWrite} />
          ))}
        </ul>
      )}
      <GlobalWindowsCard />
      {creating ? (
        <FreezeDialog open onOpenChange={setCreating} freeze={null} />
      ) : null}
    </PageTemplate>
  )
}

// ref: 87ad7a048638
