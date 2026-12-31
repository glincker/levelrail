import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useState } from 'react'
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { ExternalLinkGlassIcon, PlugGlassIcon } from '@thesvg/ui-react'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { toast } from '@/components/ui/toast'
import { useClearLogDrain, useSetLogDrain } from '../queries/apps'
import { useLogDrainFields } from '../queries/useBackupTargetFields'
import type { AppDetail, LogDrainInput, LogDrainType } from '../types/appDetail'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { LogDrainDeliveryStatus } from './LogDrainDeliveryStatus'
import { ApplyToApps } from './logDrain/ApplyToApps'
import { ExistingDestinations } from './logDrain/ExistingDestinations'

// Configure/remove card for PUT/DELETE /api/v1/apps/{name}/log-drain
// (internal/api/apps_log_drain.go): forwards this app's container logs
// to an external HTTP or syslog sink, additive to the built-in
// node-local log store (Logs tab), never a replacement for it.
export function LogDrainCard({ app }: { app: AppDetail }) {
  const existing = app.log_drain
  const fields = useLogDrainFields()
  const { t: tp } = useTranslation('integrations')
  const [type, setType] = useState<LogDrainType>(existing?.type ?? 'http')
  const [target, setTarget] = useState(existing?.target ?? '')
  const [headerName, setHeaderName] = useState(existing?.header_name ?? '')
  const [headerValue, setHeaderValue] = useState('')
  const [token, setToken] = useState('')
  const [index, setIndex] = useState(existing?.index ?? '')
  const [username, setUsername] = useState(existing?.username ?? '')
  const usesToken = type === 'splunk' || type === 'elasticsearch'
  const setLogDrain = useSetLogDrain()
  const clearLogDrain = useClearLogDrain()
  const pending = setLogDrain.isPending || clearLogDrain.isPending
  const [confirmingRemove, setConfirmingRemove] = useState(false)
  const [justSaved, setJustSaved] = useState<Partial<LogDrainInput> | null>(
    null,
  )

  // On an existing drain only edited fields go out, so a paused drain stays
  // paused and a redacted target is never written back.
  function changes(): Partial<LogDrainInput> {
    const next: Partial<LogDrainInput> = {
      type,
      target: target.trim(),
      header_name: type === 'http' ? headerName.trim() : '',
      header_value: headerValue,
      token,
      index: usesToken ? index.trim() : '',
      username: type === 'elasticsearch' ? username.trim() : '',
    }
    if (!existing) return { ...next, enabled: true }
    if (next.type === existing.type) delete next.type
    if (next.target === existing.target) delete next.target
    if (next.header_name === (existing.header_name ?? '')) {
      delete next.header_name
    }
    if (!next.header_value) delete next.header_value
    if (!next.token) delete next.token
    if (next.index === (existing.index ?? '')) delete next.index
    if (next.username === (existing.username ?? '')) delete next.username
    return next
  }

  function handleSave() {
    const enabled = existing?.enabled ?? true
    if (type !== 'syslog' && !target.trim()) {
      toast.add({
        title: tp('logDrain.targetRequired'),
        description: tp('logDrain.httpNeedsUrl'),
        type: 'error',
      })
      return
    }
    const drain = changes()
    const isNew = !existing
    setLogDrain.mutate(
      {
        name: app.name,
        drain,
      },
      {
        onSuccess: () => {
          if (isNew) setJustSaved(drain)
          setHeaderValue('')
          setToken('')
          toast.add({
            title: enabled ? tp('logDrain.saved') : tp('logDrain.paused'),
            description: enabled
              ? tp('logDrain.forwarding', { app: app.name })
              : tp('logDrain.configuredNotSent', { app: app.name }),
            type: 'success',
          })
        },
        onError: (error) => {
          toast.add({
            title: tp('logDrain.saveFailed'),
            description: error.message,
            type: 'error',
          })
        },
      },
    )
  }

  function handleRemove() {
    clearLogDrain.mutate(app.name, {
      onSuccess: () => {
        setConfirmingRemove(false)
        setJustSaved(null)
        setTarget('')
        setHeaderName('')
        setHeaderValue('')
        setToken('')
        setIndex('')
        setUsername('')
        toast.add({
          title: tp('logDrain.removed'),
          description: tp('logDrain.noLonger', { app: app.name }),
          type: 'success',
        })
      },
      onError: (error) => {
        toast.add({
          title: tp('logDrain.removeFailed'),
          description: error.message,
          type: 'error',
        })
      },
    })
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>{tp('logDrain.title')}</CardTitle>
        <CardDescription>{tp('logDrain.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <ExistingDestinations appName={app.name} />
        {existing?.enabled ? (
          <LogDrainDeliveryStatus
            appName={app.name}
            onEdit={() => {
              document.getElementById('log-drain-target')?.focus()
            }}
          />
        ) : null}
        {existing ? (
          <div className="flex items-center justify-between gap-4 rounded-lg border border-input bg-muted/50 p-3">
            <div className="flex min-w-0 items-start gap-2">
              <PlugGlassIcon
                className="mt-0.5 size-5 shrink-0 text-muted-foreground"
                aria-hidden="true"
              />
              <div className="min-w-0">
                <p className="text-sm font-medium text-foreground">
                  {existing.type === 'http'
                    ? tp('logDrain.httpWebhook')
                    : existing.type === 'splunk'
                      ? tp('logDrain.typeSplunk')
                      : existing.type === 'elasticsearch'
                        ? tp('logDrain.typeElasticsearch')
                        : tp('logDrain.syslog')}
                </p>
                <TruncatedText
                  as="p"
                  text={existing.target || tp('logDrain.localSyslog')}
                  className="truncate text-sm text-muted-foreground"
                />
              </div>
            </div>
            <Switch
              checked={existing.enabled}
              onCheckedChange={(checked) => {
                setType(existing.type)
                setTarget(existing.target)
                setLogDrain.mutate(
                  {
                    name: app.name,
                    drain: { enabled: checked },
                  },
                  {
                    onError: (error) => {
                      toast.add({
                        title: tp('logDrain.updateFailed'),
                        description: error.message,
                        type: 'error',
                      })
                    },
                  },
                )
              }}
              disabled={pending}
              aria-label={tp('logDrain.enabledAria')}
            />
          </div>
        ) : null}

        <div className="space-y-3">
          <Field>
            <FieldLabel htmlFor="log-drain-type">
              {fields.label('type', tp('logDrain.sinkType'))}
            </FieldLabel>
            <Select
              value={type}
              onValueChange={(value) => {
                if (value) {
                  setType(value)
                }
              }}
            >
              <SelectTrigger id="log-drain-type" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="http">
                  {tp('logDrain.httpWebhook')}
                </SelectItem>
                <SelectItem value="syslog">{tp('logDrain.syslog')}</SelectItem>
                <SelectItem value="splunk">
                  {tp('logDrain.typeSplunk')}
                </SelectItem>
                <SelectItem value="elasticsearch">
                  {tp('logDrain.typeElasticsearch')}
                </SelectItem>
              </SelectContent>
            </Select>
          </Field>
          <Field>
            <FieldLabel htmlFor="log-drain-target">
              {type === 'http'
                ? fields.label('target_http', tp('logDrain.endpointUrl'))
                : type === 'splunk'
                  ? fields.label('target_splunk', tp('logDrain.hecUrl'))
                  : type === 'elasticsearch'
                    ? fields.label(
                        'target_elasticsearch',
                        tp('logDrain.clusterUrl'),
                      )
                    : fields.label(
                        'target_syslog',
                        tp('logDrain.syslogAddress'),
                      )}
            </FieldLabel>
            <Input
              id="log-drain-target"
              placeholder={
                type === 'http'
                  ? 'https://collector.example.com/ingest'
                  : type === 'splunk'
                    ? 'https://splunk.example.com:8088'
                    : type === 'elasticsearch'
                      ? 'https://search.example.com:9200'
                      : tp('logDrain.udpPlaceholder')
              }
              value={target}
              onChange={(e) => {
                setTarget(e.target.value)
              }}
              disabled={pending}
            />
            <FieldDescription>
              {type === 'http'
                ? tp('logDrain.postedHint')
                : type === 'splunk'
                  ? tp('logDrain.splunkHint')
                  : type === 'elasticsearch'
                    ? tp('logDrain.elasticsearchHint')
                    : tp('logDrain.syslogHint')}
            </FieldDescription>
          </Field>
          {type === 'http' ? (
            <Collapsible>
              <CollapsibleTrigger
                className="w-auto"
                render={<Button type="button" variant="outline" size="sm" />}
              >
                {tp('logDrain.advanced')}
              </CollapsibleTrigger>
              <CollapsiblePanel className="space-y-3 pt-3">
                <Field>
                  <FieldLabel htmlFor="log-drain-header-name">
                    {fields.label('header_name', tp('logDrain.authHeaderName'))}
                  </FieldLabel>
                  <Input
                    id="log-drain-header-name"
                    placeholder="Authorization"
                    value={headerName}
                    onChange={(e) => {
                      setHeaderName(e.target.value)
                    }}
                    disabled={pending}
                  />
                </Field>
                <Field>
                  <FieldLabel htmlFor="log-drain-header-value">
                    {fields.label(
                      'header_value',
                      tp('logDrain.authHeaderValue'),
                    )}
                  </FieldLabel>
                  <Input
                    id="log-drain-header-value"
                    type="password"
                    autoComplete="off"
                    placeholder={existing?.header_set ? '********' : ''}
                    value={headerValue}
                    onChange={(e) => {
                      setHeaderValue(e.target.value)
                    }}
                    disabled={pending || headerName.trim() === ''}
                  />
                  <FieldDescription>
                    {fields.help('header_value', '')}
                  </FieldDescription>
                </Field>
              </CollapsiblePanel>
            </Collapsible>
          ) : null}
          {type === 'elasticsearch' ? (
            <Field>
              <FieldLabel htmlFor="log-drain-username">
                {fields.label('username', tp('logDrain.username'))}
              </FieldLabel>
              <Input
                id="log-drain-username"
                autoComplete="off"
                value={username}
                onChange={(e) => {
                  setUsername(e.target.value)
                }}
                disabled={pending}
              />
              <FieldDescription>{fields.help('username', '')}</FieldDescription>
            </Field>
          ) : null}
          {usesToken ? (
            <>
              <Field>
                <FieldLabel htmlFor="log-drain-token">
                  {type === 'elasticsearch'
                    ? fields.label('credential', tp('logDrain.password'))
                    : fields.label('token', tp('logDrain.hecToken'))}
                </FieldLabel>
                <Input
                  id="log-drain-token"
                  type="password"
                  autoComplete="off"
                  placeholder={existing?.token_set ? '********' : ''}
                  value={token}
                  onChange={(e) => {
                    setToken(e.target.value)
                  }}
                  disabled={pending}
                />
                <FieldDescription>
                  {type === 'elasticsearch'
                    ? fields.help('credential', '')
                    : fields.help('token', '')}
                </FieldDescription>
              </Field>
              <Field>
                <FieldLabel htmlFor="log-drain-index">
                  {type === 'elasticsearch'
                    ? fields.label(
                        'index_elasticsearch',
                        tp('logDrain.indexName'),
                      )
                    : fields.label('index', tp('logDrain.index'))}
                </FieldLabel>
                <Input
                  id="log-drain-index"
                  value={index}
                  onChange={(e) => {
                    setIndex(e.target.value)
                  }}
                  disabled={pending}
                />
              </Field>
            </>
          ) : null}
          <div className="flex items-center gap-2">
            <Button
              type="button"
              size="sm"
              disabled={pending}
              onClick={handleSave}
            >
              <ExternalLinkGlassIcon className="size-5" aria-hidden="true" />
              {setLogDrain.isPending
                ? tp('logDrain.saving')
                : existing
                  ? tp('logDrain.update')
                  : tp('logDrain.save')}
            </Button>
            {existing ? (
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={pending}
                onClick={() => {
                  setConfirmingRemove(true)
                }}
              >
                {clearLogDrain.isPending
                  ? tp('logDrain.removing')
                  : tp('logDrain.remove')}
              </Button>
            ) : null}
          </div>
        </div>
        {justSaved ? (
          <ApplyToApps
            appName={app.name}
            drain={justSaved}
            onClose={() => {
              setJustSaved(null)
            }}
          />
        ) : null}
      </CardContent>
      <ConfirmDialog
        open={confirmingRemove}
        onOpenChange={setConfirmingRemove}
        title={tp('logDrain.removeTitle')}
        description={tp('logDrain.removeBody', { app: app.name })}
        confirmLabel={tp('logDrain.removeConfirm')}
        tone="destructive"
        pending={clearLogDrain.isPending}
        onConfirm={handleRemove}
      />
    </Card>
  )
}
