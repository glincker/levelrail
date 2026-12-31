import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { ServerGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '../../hooks/useAbilities'
import { useConnectableDatabases } from '../../queries/appConnections'
import { appDetailQueryOptions } from '../../queries/apps'
import {
  databasePoolerQuery,
  useSetDatabasePooler,
} from '../../queries/databasePooler'
import type { AppDetail } from '../../types/appDetail'
import { RedeployOffer } from './RedeployOffer'

function linkedNames(app: AppDetail): Set<string> {
  const names = Object.values(app.database_env ?? {}).map((e) => e.database)
  if (app.database_attachment) {
    names.push(app.database_attachment.database_name)
  }
  return new Set(names)
}

// Renders only when exactly one linked database is Postgres: otherwise which one is a guess.
export function PoolerFix({ appName }: { appName: string }) {
  const app = useQuery(appDetailQueryOptions(appName))
  const databases = useConnectableDatabases(appName)
  if (!app.data || !databases.data) return null
  const linked = linkedNames(app.data)
  const postgres = databases.data.filter(
    (d) => d.engine === 'postgres' && linked.has(d.name),
  )
  const only = postgres.length === 1 ? postgres[0] : undefined
  if (!only) return null
  return <PoolerButton appName={appName} database={only.name} />
}

function PoolerButton({
  appName,
  database,
}: {
  appName: string
  database: string
}) {
  const { t } = useTranslation('fixit')
  const { can } = useAbilities()
  const pooler = useQuery(databasePoolerQuery(database))
  const setPooler = useSetDatabasePooler(database)
  const [open, setOpen] = useState(false)
  if (!pooler.data) return null

  if (pooler.data.enabled) {
    return (
      <div className="flex flex-wrap items-center gap-2">
        <p className="text-xs text-muted-foreground">
          {t('actions.poolerAlready', { database })}
        </p>
        <RedeployOffer appName={appName} />
      </div>
    )
  }
  if (!can('write:sensitive')) return null

  const enable = () => {
    setPooler.mutate(
      { enabled: true },
      {
        onSuccess: () => {
          setOpen(false)
          toast.add({
            title: t('actions.poolerOn', { database }),
            type: 'success',
          })
        },
        onError: (error) => toast.add({ title: error.message, type: 'error' }),
      },
    )
  }

  return (
    <>
      <Button
        type="button"
        variant="outline"
        size="sm"
        onClick={() => setOpen(true)}
      >
        <ServerGlassIcon size="1.4em" aria-hidden="true" />
        {t('actions.poolerButton')}
      </Button>
      <ModalShell open={open} onOpenChange={setOpen} size="sm" focusBody>
        <div className="grid gap-4">
          <ModalHeader>
            <DialogTitle>{t('actions.poolerTitle', { database })}</DialogTitle>
            <DialogDescription>{t('actions.poolerBody')}</DialogDescription>
          </ModalHeader>
          <ModalFooter>
            <Button
              type="button"
              variant="outline"
              onClick={() => setOpen(false)}
            >
              {t('actions.cancel')}
            </Button>
            <Button
              type="button"
              disabled={setPooler.isPending}
              onClick={enable}
            >
              {t('actions.poolerConfirm')}
            </Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </>
  )
}

// ref: c01d1ad78114
