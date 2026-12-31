import { useState } from 'react'
import { Trans, useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import {
  DatabaseGlassIcon,
  PlugGlassIcon,
  ServerGlassIcon,
  Share2GlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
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
import { LoadError } from './LoadError'
import {
  useAppConnections,
  useConnectableDatabases,
  useCreateAppConnection,
  useDeleteAppConnection,
  useTestAppConnection,
  type AppConnection,
} from '../queries/appConnections'
import type { AppDetail } from '../types/appDetail'
import { SetupLink } from '@/components/SetupLink'

// "Connections" section for the app detail page: the DatabaseEnv-map-
// backed sibling of DatabaseAttachmentCard's single-slot "Database"
// section, letting an app connect to more than one managed database
// (e.g. its own Postgres plus a shared Redis cache) without hand-editing
// app.yaml. Every entry here is system-managed (injected by the
// reconciler at container start, POST/GET/DELETE
// /api/v1/apps/{name}/connections), never something an operator should
// hand-edit in the Env editor: the badge on each row makes that
// distinction visible so nobody is surprised when a manual edit to the
// same key gets silently overwritten at the next deploy.
const fieldOptions = [
  { value: 'url', labelKey: 'fieldUrl' },
  { value: 'host', labelKey: 'fieldHost' },
  { value: 'port', labelKey: 'fieldPort' },
  { value: 'username', labelKey: 'fieldUsername' },
  { value: 'password', labelKey: 'fieldPassword' },
  { value: 'database', labelKey: 'fieldDatabase' },
]

function ConnectionReachabilityBadge({
  connection,
}: Readonly<{ connection: AppConnection }>) {
  const { t } = useTranslation('common')
  if (!connection.cross_node) {
    return <Badge variant="outline">{t('databaseConnections.sameNode')}</Badge>
  }
  if (connection.mesh_dns) {
    return (
      <Badge variant="success">
        <Share2GlassIcon className="size-4.5" aria-hidden="true" />
        {t('databaseConnections.crossMesh')}
      </Badge>
    )
  }
  return (
    <Badge variant="destructive">
      <TriangleAlertGlassIcon
        className="size-6 text-tone-warning"
        aria-hidden="true"
      />
      {t('databaseConnections.crossNoMesh')}
    </Badge>
  )
}

function ConnectionTest({
  appName,
  envVar,
}: Readonly<{ appName: string; envVar: string }>) {
  const { t } = useTranslation('common')
  const test = useTestAppConnection(appName)
  const result = test.data?.result
  return (
    <div className="space-y-1">
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={test.isPending}
        onClick={() => test.mutate(envVar)}
      >
        <PlugGlassIcon className="size-5" aria-hidden="true" />
        {test.isPending
          ? t('connectionTest.testing')
          : t('connectionTest.button')}
      </Button>
      <output className="block text-sm" aria-live="polite">
        {result ? (
          <span
            className={result === 'ok' ? 'text-foreground' : 'text-destructive'}
          >
            {t(`connectionTest.result.${result}`)}
          </span>
        ) : null}
        {test.data?.detail ? (
          <span className="block break-all text-muted-foreground">
            {test.data.detail}
          </span>
        ) : null}
        {test.isError ? (
          <span className="text-destructive">{test.error.message}</span>
        ) : null}
      </output>
    </div>
  )
}

function ConnectionRow({
  appName,
  connection,
  onDisconnect,
  pending,
}: Readonly<{
  appName: string
  connection: AppConnection
  onDisconnect: (envVar: string) => void
  pending: boolean
}>) {
  const { t } = useTranslation('common')
  const [confirmOpen, setConfirmOpen] = useState(false)

  return (
    <div className="flex flex-wrap items-start justify-between gap-4 rounded-lg border border-border p-3">
      <div className="flex items-start gap-2">
        <PlugGlassIcon
          className="mt-0.5 size-5 shrink-0 text-muted-foreground"
          aria-hidden="true"
        />
        <div className="space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <code className="break-all font-mono text-sm font-medium text-foreground">
              {connection.env_var}
            </code>
            <Badge variant="muted">
              {t('databaseConnections.systemManaged')}
            </Badge>
            <ConnectionReachabilityBadge connection={connection} />
          </div>
          <p className="text-sm text-muted-foreground">
            <Trans
              t={t}
              i18nKey="databaseConnections.resolvesTo"
              values={{
                database: connection.database_name,
                field: connection.field,
                host: connection.host,
              }}
              components={{
                code: <code className="break-all font-mono" />,
              }}
            />
          </p>
          {connection.cross_node && !connection.mesh_dns ? (
            <p className="text-sm text-destructive">
              {t('databaseConnections.unreachable')}
            </p>
          ) : null}
          <ConnectionTest appName={appName} envVar={connection.env_var} />
          <LazyConnectedDatabaseActions
            databaseName={connection.database_name}
          />
        </div>
      </div>
      <DisconnectConnectionDialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        title={t('databaseConnections.removeTitle')}
        description={
          <Trans
            t={t}
            i18nKey="databaseConnections.removeBody"
            values={{ envVar: connection.env_var }}
            components={{ code: <code className="break-all font-mono" /> }}
          />
        }
        pending={pending}
        actionLabel={t('databaseConnections.remove')}
        pendingLabel={t('databaseConnections.removing')}
        onConfirm={() => {
          onDisconnect(connection.env_var)
          setConfirmOpen(false)
        }}
      />
    </div>
  )
}

export function DatabaseConnectionsCard({ app }: { app: AppDetail }) {
  const { t } = useTranslation('common')
  const [selectedDatabase, setSelectedDatabase] = useState('')
  const [field, setField] = useState('url')
  const [envVar, setEnvVar] = useState('')
  const [showAdvanced, setShowAdvanced] = useState(false)

  const queryClient = useQueryClient()
  const connectionsQuery = useAppConnections(app.name)
  const connectableQuery = useConnectableDatabases(app.name)
  const connections = connectionsQuery.data ?? []
  const candidates = connectableQuery.data ?? []

  const createConnection = useCreateAppConnection(app.name)
  const deleteConnection = useDeleteAppConnection(app.name)

  function handleConnect() {
    if (!selectedDatabase) {
      return
    }
    createConnection.mutate(
      { database: selectedDatabase, field, envVar: envVar || undefined },
      {
        onSuccess: (result) => {
          setSelectedDatabase('')
          setEnvVar('')
          setShowAdvanced(false)
          void offerRestart(
            queryClient,
            app.name,
            t('databaseConnections.connected'),
            t('databaseConnections.gets', {
              app: app.name,
              database: result.database_name,
              envVar: result.env_var,
            }),
          )
        },
        onError: (error) => {
          toast.add({
            title: t('databaseConnections.connectFailed'),
            description: error.message,
            type: 'error',
          })
        },
      },
    )
  }

  function handleDisconnect(targetEnvVar: string) {
    deleteConnection.mutate(targetEnvVar, {
      onSuccess: () => {
        void offerRestart(
          queryClient,
          app.name,
          t('databaseConnections.removed'),
          t('databaseConnections.drops', {
            app: app.name,
            envVar: targetEnvVar,
          }),
        )
      },
      onError: (error) => {
        toast.add({
          title: t('databaseConnections.removeFailed'),
          description: error.message,
          type: 'error',
        })
      },
    })
  }

  const suggestions = candidates.filter((d) => !d.already_connected)

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('databaseConnections.title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        {connectionsQuery.isError && !connectionsQuery.data ? (
          <LoadError
            error={connectionsQuery.error}
            onRetry={() => void connectionsQuery.refetch()}
          />
        ) : connections.length > 0 ? (
          <div className="space-y-2">
            {connections.map((c) => (
              <ConnectionRow
                key={c.env_var}
                appName={app.name}
                connection={c}
                onDisconnect={handleDisconnect}
                pending={
                  deleteConnection.isPending &&
                  deleteConnection.variables === c.env_var
                }
              />
            ))}
          </div>
        ) : (
          <p className="text-sm text-muted-foreground">
            {t('databaseConnections.empty')}
          </p>
        )}

        <div className="space-y-3 border-t border-border pt-4">
          {connectableQuery.isError && !connectableQuery.data ? (
            <LoadError
              error={connectableQuery.error}
              onRetry={() => void connectableQuery.refetch()}
            />
          ) : candidates.length === 0 ? (
            <p className="text-sm text-muted-foreground">
              {t('databaseAttachment.noDatabases')}{' '}
              <SetupLink to="/databases/new" labelKey="createDatabase" />
            </p>
          ) : (
            <Field>
              <FieldLabel htmlFor="connection-database-select">
                {t('databaseConnections.connectLabel')}
              </FieldLabel>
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
                    id="connection-database-select"
                    className="w-full"
                  >
                    <SelectValue
                      placeholder={t('databaseConnections.choose')}
                    />
                  </SelectTrigger>
                  <SelectContent>
                    {candidates.map((d) => (
                      <SelectItem key={d.name} value={d.name}>
                        <span className="flex items-center gap-1.5">
                          {d.name} ({d.engine})
                          {d.cross_node ? (
                            <ServerGlassIcon
                              className="size-5 text-muted-foreground"
                              aria-hidden="true"
                            />
                          ) : null}
                        </span>
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
                <Button
                  type="button"
                  size="sm"
                  disabled={createConnection.isPending || !selectedDatabase}
                  onClick={handleConnect}
                >
                  <DatabaseGlassIcon className="size-5" aria-hidden="true" />
                  {createConnection.isPending
                    ? t('databaseConnections.connecting')
                    : t('databaseConnections.connect')}
                </Button>
              </div>
              {suggestions.length > 0 && !selectedDatabase ? (
                <FieldDescription>
                  {t('databaseConnections.suggested', {
                    names: suggestions.map((d) => d.name).join(', '),
                  })}
                  {suggestions.some((d) => d.cross_node)
                    ? t('databaseConnections.differentNode')
                    : ''}
                </FieldDescription>
              ) : null}
              <button
                type="button"
                className="text-left text-sm text-muted-foreground underline-offset-2 hover:underline"
                onClick={() => setShowAdvanced((v) => !v)}
              >
                {showAdvanced
                  ? t('databaseConnections.hideOptions')
                  : t('databaseConnections.showOptions')}
              </button>
              {showAdvanced ? (
                <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                  <Field>
                    <FieldLabel htmlFor="connection-env-var">
                      {t('databaseConnections.envVarName')}
                    </FieldLabel>
                    <Input
                      id="connection-env-var"
                      value={envVar}
                      onChange={(e) => setEnvVar(e.target.value)}
                      placeholder={t('databaseConnections.autoGenerated')}
                    />
                  </Field>
                  <Field>
                    <FieldLabel htmlFor="connection-field">
                      {t('databaseConnections.field')}
                    </FieldLabel>
                    <Select
                      value={field}
                      onValueChange={(value) => {
                        if (value) {
                          setField(value)
                        }
                      }}
                    >
                      <SelectTrigger id="connection-field">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {fieldOptions.map((opt) => (
                          <SelectItem key={opt.value} value={opt.value}>
                            {t(`databaseConnections.${opt.labelKey}`)}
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
                  i18nKey="databaseConnections.blankHint"
                  components={{ code: <code className="font-mono" /> }}
                />
              </FieldDescription>
            </Field>
          )}
          <QuickDatabaseButton app={app} link="connection" />
        </div>
      </CardContent>
    </Card>
  )
}
