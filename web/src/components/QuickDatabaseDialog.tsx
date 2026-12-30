import { useId, useState } from 'react'
import { CopyCommandButton } from './CopyCommandButton'
import { activeClient } from '../lib/cliCommand'
import { createDatabaseCommand } from '../lib/createCommands'
import { WhyDisabled } from './WhyDisabled'
import { Trans, useTranslation } from 'react-i18next'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import { Banner } from '@/components/ui/banner'
import { ExistingVolumeError } from '../lib/apiError'
import { expectedEnvVar } from '../lib/databaseCatalog'
import { summarizeDatabaseStatus } from '../lib/databaseStatus'
import {
  DEFAULT_QUICK_ENGINE,
  quickDatabaseName,
  quickDatabaseProblem,
} from '../lib/quickDatabase'
import { useSetAppDatabase } from '../queries/apps'
import { useCreateAppConnection } from '../queries/appConnections'
import { useDatabaseEnginesOptional } from '../queries/databaseEngines'
import {
  databaseStatusQueryOptions,
  useCreateDatabase,
} from '../queries/databases'
import { restartForServices } from '../lib/offerRestart'
import { useDatabaseNameFree } from '../hooks/useDatabaseNameFree'
import { ExistingVolumePrompt } from './ExistingVolumePrompt'
import { QuickDatabaseFields } from './QuickDatabaseFields'
import type { AppDetail } from '../types/appDetail'

const STATUS_POLL_MS = 3000

// Creates a database next to the app and links it, without leaving the page.
export function QuickDatabaseDialog({
  app,
  link,
  onClose,
}: {
  app: AppDetail
  link: 'connection' | 'attachment'
  onClose: () => void
}) {
  const { t } = useTranslation('quickDatabase')
  const { t: tc } = useTranslation('common')
  const { t: tSvc } = useTranslation('appServices')
  const queryClient = useQueryClient()
  const formId = useId()
  const [engine, setEngine] = useState(DEFAULT_QUICK_ENGINE)
  const [name, setName] = useState(() => quickDatabaseName(app.name))
  const [createdName, setCreatedName] = useState<string | null>(null)
  const [envVar, setEnvVar] = useState<string | null>(null)

  const engines = useDatabaseEnginesOptional().data ?? []
  const version = engines.find((e) => e.id === engine)?.default_version
  const free = useDatabaseNameFree(name, createdName === null)
  const problem =
    createdName === null ? quickDatabaseProblem(engine, name, free) : null

  const create = useCreateDatabase()
  const connect = useCreateAppConnection(app.name)
  const attach = useSetAppDatabase()
  const linking = connect.isPending || attach.isPending
  const busy = create.isPending || linking
  const linkError = link === 'connection' ? connect.error : attach.error

  const status = useQuery({
    ...databaseStatusQueryOptions(createdName ?? ''),
    enabled: createdName !== null,
    refetchInterval: (q) =>
      summarizeDatabaseStatus(q.state.data ?? []).variant === 'success'
        ? false
        : STATUS_POLL_MS,
  })
  const conditions = status.data ?? []
  const ready = summarizeDatabaseStatus(conditions).variant === 'success'
  const blocked = conditions.find((c) => c.Status === 'False')

  function linkDatabase(databaseName: string) {
    const options = {
      onSuccess: (result: { env_var: string }) => {
        setEnvVar(result.env_var)
      },
    }
    if (link === 'connection') {
      connect.mutate({ database: databaseName, field: 'url' }, options)
    } else {
      attach.mutate({ name: app.name, databaseName, field: 'url' }, options)
    }
  }

  function createAndLink(existing?: 'reuse' | 'discard') {
    if (!version) return
    create.mutate(
      {
        name: name.trim(),
        engine,
        version,
        project_id: app.project_id,
        node_id: app.node_id ?? '',
        existing_volume: existing,
      },
      {
        onSuccess: (created) => {
          setCreatedName(created.name)
          linkDatabase(created.name)
        },
      },
    )
  }

  const expected = expectedEnvVar(engine, 'url')
  const command =
    createdName === null && !problem && version
      ? createDatabaseCommand(activeClient(), {
          name: name.trim(),
          engine,
          version,
          nodeId: app.node_id,
          projectId: app.project_id,
          notes: [{ key: 'link', detail: app.name }],
        })
      : null
  const overrides =
    link === 'attachment' &&
    createdName === null &&
    app.env?.[expected] !== undefined

  return (
    <ModalShell
      open
      size="md"
      keepOpenOnOutsidePress
      focusBody
      title={t('title')}
      subtitle={t('subtitle', { app: app.name })}
      onOpenChange={(next) => {
        // Closing mid create would leave a database that is never connected.
        if (!next && !busy) onClose()
      }}
    >
      <form
        id={formId}
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          if (createdName) linkDatabase(createdName)
          else if (!problem) createAndLink()
        }}
      >
        <QuickDatabaseFields
          engine={engine}
          name={name}
          problem={problem}
          disabled={busy || createdName !== null}
          onEngineChange={setEngine}
          onNameChange={setName}
        />
        {overrides ? (
          <Banner
            variant="warning"
            title={
              <Trans
                t={tc}
                i18nKey="databaseAttachment.collision"
                values={{ envVar: expected }}
                components={{ code: <code className="font-mono" /> }}
              />
            }
          />
        ) : null}
        {create.error instanceof ExistingVolumeError ? (
          <ExistingVolumePrompt
            volumes={create.error.volumes}
            pending={create.isPending}
            onChoose={createAndLink}
          />
        ) : create.error ? (
          <Banner variant="critical" title={create.error.message} />
        ) : null}
        {linkError && !envVar ? (
          <Banner
            variant="critical"
            title={t('linkFailed', { error: linkError.message })}
          />
        ) : null}
        <p role="status" className="text-sm text-muted-foreground">
          {envVar
            ? t(ready ? 'ready' : 'provisioning', {
                name: createdName,
                envVar,
              })
            : null}
        </p>
        {envVar && !ready && blocked ? (
          <Banner variant="warning" title={blocked.Message} />
        ) : null}
        <ModalFooter
          status={
            <WhyDisabled
              reasons={[
                createdName === null && !version && 'loading',
                !!problem && 'nameInvalid',
              ]}
            />
          }
        >
          {envVar ? (
            <>
              <Button
                type="button"
                variant="outline"
                onClick={() => {
                  void restartForServices(queryClient, app.name)
                  onClose()
                }}
              >
                {tSvc('backing.restartNow')}
              </Button>
              <Button type="button" onClick={onClose}>
                {t('done')}
              </Button>
            </>
          ) : (
            <>
              <Button
                type="button"
                variant="ghost"
                disabled={busy}
                onClick={onClose}
              >
                {t('cancel')}
              </Button>
              <CopyCommandButton command={command} />
              <Button
                type="submit"
                form={formId}
                disabled={
                  busy || (createdName === null && (!!problem || !version))
                }
              >
                {create.isPending
                  ? t('creating')
                  : linking
                    ? t('connecting')
                    : createdName
                      ? t('connectAgain')
                      : t('submit')}
              </Button>
            </>
          )}
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 4b7541fc0bf9
