import { useContext, useState } from 'react'
import { QueryClientContext } from '@tanstack/react-query'
import { Trans, useTranslation } from 'react-i18next'
import { DatabaseGlassIcon, PlugGlassIcon } from '@thesvg/ui-react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { toast } from '@/components/ui/toast'
import { offerRestart } from '../lib/offerRestart'
import { DisconnectConnectionDialog } from './ConnectionCard'
import { LazyConnectedDatabaseActions } from './apps/backing/LazyConnectedDatabaseActions'
import { QuickDatabaseButton } from './QuickDatabaseButton'
import { useSetAppDatabase, useClearAppDatabase } from '../queries/apps'
import { useDatabases } from '../queries/databases'
import { expectedEnvVar } from '../lib/databaseCatalog'
import type { AppDetail } from '../types/appDetail'
import { LoadError } from './LoadError'
import { SetupLink } from '@/components/SetupLink'

// Attach/detach card for PUT/DELETE /api/v1/apps/{name}/database
// (internal/api/apps_database.go): lets an app claim an existing managed
// database as a connection env var source without hand-editing app.yaml,
// the same "attach a resource, credentials just show up as an env var"
// story StorageAttachmentCard already tells for object storage, applied
// to a database (feature parity baseline this platform targets).
//
// The env var is left empty unless typed, so the server's engine default applies.
const fieldOptions = [
  'url',
  'host',
  'port',
  'username',
  'password',
  'database',
] as const

export function DatabaseAttachmentCard({ app }: { app: AppDetail }) {
  const { t } = useTranslation('common')
  // Context read, not useQueryClient: the card also renders without a provider.
  const queryClient = useContext(QueryClientContext)
  const [selectedDatabase, setSelectedDatabase] = useState('')
  const [envVar, setEnvVar] = useState('')
  const [field, setField] = useState('url')
  const [showAdvanced, setShowAdvanced] = useState(false)
  const [confirmOpen, setConfirmOpen] = useState(false)

  const databasesQuery = useDatabases()
  const databases = databasesQuery.data ?? []
  const setAppDatabase = useSetAppDatabase()
  const clearAppDatabase = useClearAppDatabase()
  const pending = setAppDatabase.isPending || clearAppDatabase.isPending

  const attachment = app.database_attachment
  const attachedDatabase = databases.find(
    (d) => d.name === attachment?.database_name,
  )

  const chosen = databases.find((d) => d.name === selectedDatabase)
  const typedEnvVar = envVar.trim()
  const expected =
    chosen && !chosen.external
      ? expectedEnvVar(chosen.engine, field)
      : 'DATABASE_URL'
  const effectiveEnvVar = typedEnvVar || expected
  const collidingEnvKey =
    !attachment && chosen && app.env?.[effectiveEnvVar] !== undefined
      ? effectiveEnvVar
      : undefined
  const code = { code: <code className="font-mono" /> }

  function handleAttach() {
    if (!selectedDatabase) {
      return
    }
    setAppDatabase.mutate(
      {
        name: app.name,
        databaseName: selectedDatabase,
        envVar: typedEnvVar || undefined,
        field: field || undefined,
      },
      {
        onSuccess: (result) => {
          setSelectedDatabase('')
          void offerRestart(
            queryClient,
            app.name,
            t('databaseAttachment.attached'),
            t('databaseAttachment.attachedBody', {
              app: app.name,
              envVar: result.env_var,
            }),
          )
        },
        onError: (error) => {
          toast.add({
            title: t('databaseAttachment.attachFailed'),
            description: error.message,
            type: 'error',
          })
        },
      },
    )
  }

  function handleDetach() {
    clearAppDatabase.mutate(app.name, {
      onSuccess: () => {
        setConfirmOpen(false)
        void offerRestart(
          queryClient,
          app.name,
          t('databaseAttachment.detached'),
          t('databaseAttachment.detachedBody', { app: app.name }),
        )
      },
      onError: (error) => {
        toast.add({
          title: t('databaseAttachment.detachFailed'),
          description: error.message,
          type: 'error',
        })
      },
    })
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('databaseAttachment.title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        {attachment ? (
          <div className="flex items-center justify-between gap-4">
            <div className="flex items-start gap-2">
              <PlugGlassIcon
                className="mt-0.5 size-5 shrink-0 text-muted-foreground"
                aria-hidden="true"
              />
              <div>
                <p className="text-sm font-medium text-foreground">
                  {attachedDatabase?.name ?? attachment.database_name}
                </p>
                <p className="text-sm text-muted-foreground">
                  <Trans
                    t={t}
                    i18nKey="databaseAttachment.injected"
                    values={{
                      envVar: attachment.env_var,
                      field: attachment.field,
                    }}
                    components={code}
                  />
                </p>
                <div className="mt-2">
                  <LazyConnectedDatabaseActions
                    databaseName={attachment.database_name}
                  />
                </div>
              </div>
            </div>
            <DisconnectConnectionDialog
              open={confirmOpen}
              onOpenChange={setConfirmOpen}
              title={t('databaseAttachment.detachTitle')}
              description={
                <Trans
                  t={t}
                  i18nKey="databaseAttachment.detachBody"
                  values={{ app: app.name, envVar: attachment.env_var }}
                  components={code}
                />
              }
              pending={clearAppDatabase.isPending}
              actionLabel={t('databaseAttachment.detach')}
              pendingLabel={t('databaseAttachment.detaching')}
              onConfirm={handleDetach}
            />
          </div>
        ) : (
          <div className="space-y-3">
            <p className="text-sm text-muted-foreground">
              {t('databaseAttachment.none')}
            </p>
            {databasesQuery.isError ? (
              <LoadError
                error={databasesQuery.error}
                onRetry={() => void databasesQuery.refetch()}
              />
            ) : databases.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                {t('databaseAttachment.noDatabases')}{' '}
                <SetupLink to="/databases/new" labelKey="createDatabase" />
              </p>
            ) : (
              <Field>
                <FieldLabel htmlFor="database-attach-select">
                  {t('databaseAttachment.title')}
                </FieldLabel>
                {collidingEnvKey ? (
                  <Banner
                    variant="warning"
                    title={
                      <Trans
                        t={t}
                        i18nKey="databaseAttachment.collision"
                        values={{ envVar: collidingEnvKey }}
                        components={code}
                      />
                    }
                  />
                ) : null}
                <div className="flex items-center gap-2">
                  <Select
                    value={selectedDatabase}
                    onValueChange={(value) => {
                      if (value) {
                        setSelectedDatabase(value)
                      }
                    }}
                  >
                    <SelectTrigger
                      id="database-attach-select"
                      className="w-full"
                    >
                      <SelectValue
                        placeholder={t('databaseAttachment.choose')}
                      />
                    </SelectTrigger>
                    <SelectContent>
                      {databases.map((d) => (
                        <SelectItem key={d.name} value={d.name}>
                          {d.name} ({d.engine})
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                  <Button
                    type="button"
                    size="sm"
                    disabled={pending || !selectedDatabase}
                    onClick={handleAttach}
                  >
                    <DatabaseGlassIcon className="size-5" aria-hidden="true" />
                    {setAppDatabase.isPending
                      ? t('databaseAttachment.attaching')
                      : t('databaseAttachment.attach')}
                  </Button>
                </div>
                <button
                  type="button"
                  className="text-left text-sm text-muted-foreground underline-offset-2 hover:underline"
                  onClick={() => setShowAdvanced((v) => !v)}
                >
                  {showAdvanced
                    ? t('databaseAttachment.hideOptions')
                    : t('databaseAttachment.showOptions')}
                </button>
                {showAdvanced ? (
                  <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                    <Field>
                      <FieldLabel htmlFor="database-attach-env-var">
                        {t('databaseAttachment.envVarLabel')}
                      </FieldLabel>
                      <Input
                        id="database-attach-env-var"
                        value={envVar}
                        onChange={(e) => setEnvVar(e.target.value)}
                        placeholder={expected}
                      />
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="database-attach-field">
                        {t('databaseAttachment.fieldLabel')}
                      </FieldLabel>
                      <Select
                        value={field}
                        onValueChange={(value) => {
                          if (value) {
                            setField(value)
                          }
                        }}
                      >
                        <SelectTrigger id="database-attach-field">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          {fieldOptions.map((opt) => (
                            <SelectItem key={opt} value={opt}>
                              {t(`databaseAttachment.fields.${opt}`)}
                            </SelectItem>
                          ))}
                        </SelectContent>
                      </Select>
                    </Field>
                  </div>
                ) : null}
                <FieldDescription>
                  <Trans
                    t={t}
                    i18nKey="databaseAttachment.specNote"
                    values={{ syntax: '{ from: "<database>.<field>" }' }}
                    components={code}
                    shouldUnescape
                  />
                </FieldDescription>
              </Field>
            )}
            <QuickDatabaseButton app={app} link="attachment" />
          </div>
        )}
      </CardContent>
    </Card>
  )
}
