import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { toast, toastAction } from '@/components/ui/toast'
import i18n from '@/i18n'
import {
  appConnectionKeys,
  createAppConnection,
} from '../queries/appConnections'
import { databaseEnginesQueryOptions } from '../queries/databaseEngines'
import { createDatabase, databaseKeys } from '../queries/databases'
import type { AppDetail } from '../types/appDetail'

// Runs after the app exists, so a failure here never undoes the app.
export function useAddQuickDatabase() {
  const queryClient = useQueryClient()
  const navigate = useNavigate()
  const [pending, setPending] = useState(false)

  async function add(
    app: Pick<AppDetail, 'name' | 'node_id' | 'project_id'>,
    db: { engine: string; name: string },
  ): Promise<void> {
    setPending(true)
    let created = ''
    try {
      await i18n.loadNamespaces('quickDatabase')
      const engines = await queryClient.ensureQueryData(
        databaseEnginesQueryOptions(),
      )
      const version = engines.find((e) => e.id === db.engine)?.default_version
      const resource = await createDatabase({
        name: db.name.trim(),
        engine: db.engine,
        version: version ?? '',
        project_id: app.project_id,
        node_id: app.node_id ?? '',
      })
      created = resource.name
      await createAppConnection(app.name, { database: created, field: 'url' })
    } catch (error) {
      const values = {
        ns: 'quickDatabase',
        app: app.name,
        name: created,
        error: error instanceof Error ? error.message : '',
      }
      toast.add({
        title: created
          ? i18n.t('afterCreate.linkFailed', values)
          : i18n.t('afterCreate.createFailed', values),
        description: i18n.t('afterCreate.retry', values),
        type: 'error',
        timeout: 0,
        actionProps: toastAction(i18n.t('afterCreate.open', values), () => {
          void navigate({
            to: '/apps/$name/integrations',
            params: { name: app.name },
          })
        }),
      })
    } finally {
      void queryClient.invalidateQueries({ queryKey: databaseKeys.all })
      void queryClient.invalidateQueries({ queryKey: appConnectionKeys.all })
      setPending(false)
    }
  }

  return { add, pending }
}

// ref: 8990a1033776
