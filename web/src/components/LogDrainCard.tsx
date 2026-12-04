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
  const setLogDrain = useSetLogDrain()
  const clearLogDrain = useClearLogDrain()
  const pending = setLogDrain.isPending || clearLogDrain.isPending

  // On an existing drain only edited fields go out, so a paused drain stays
  // paused and a redacted target is never written back.
  function changes(): Partial<LogDrainInput> {
    const next: Partial<LogDrainInput> = {
      type,
      target: target.trim(),
      header_name: type === 'http' ? headerName.trim() : '',
      header_value: headerValue,
    }
    if (!existing) return { ...next, enabled: true }
    if (next.type === existing.type) delete next.type
    if (next.target === existing.target) delete next.target
    if (next.header_name === (existing.header_name ?? '')) {
      delete next.header_name
    }
    if (!next.header_value) delete next.header_value
    return next
  }

  function handleSave() {
    const enabled = existing?.enabled ?? true
    if (type === 'http' && !target.trim()) {
      toast.add({
        title: 'Target required.',
        description: 'An HTTP drain needs a URL to POST log lines to.',
        type: 'error',
      })
      return
    }
    setLogDrain.mutate(
      {
        name: app.name,
        drain: changes(),
      },
      {
        onSuccess: () => {
          setHeaderValue('')
          toast.add({
            title: enabled ? 'Log drain saved.' : 'Log drain paused.',
            description: `${app.name}'s logs ${enabled ? 'now forward to' : 'are configured for, but not currently sent to,'} this sink.`,
            type: 'success',
          })
        },
        onError: (error) => {
          toast.add({
            title: 'Could not save log drain.',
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
        setTarget('')
        setHeaderName('')
        setHeaderValue('')
        toast.add({
          title: 'Log drain removed.',
          description: `${app.name}'s logs are no longer forwarded externally.`,
          type: 'success',
        })
      },
      onError: (error) => {
        toast.add({
          title: 'Could not remove log drain.',
          description: error.message,
          type: 'error',
        })
      },
    })
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle>Log drain</CardTitle>
        <CardDescription>
          Forward this app&apos;s container logs to an external HTTP endpoint or
          syslog server, in addition to the built-in log store above.
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        {existing ? (
          <div className="flex items-center justify-between gap-4 rounded-lg border border-input bg-muted/50 p-3">
            <div className="flex min-w-0 items-start gap-2">
              <PlugGlassIcon
                className="mt-0.5 size-5 shrink-0 text-muted-foreground"
                aria-hidden="true"
              />
              <div className="min-w-0">
                <p className="text-sm font-medium text-foreground">
                  {existing.type === 'http' ? 'HTTP webhook' : 'Syslog'}
                </p>
                <p className="truncate text-sm text-muted-foreground">
                  {existing.target || 'local syslog daemon'}
                </p>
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
                        title: 'Could not update log drain.',
                        description: error.message,
                        type: 'error',
                      })
                    },
                  },
                )
              }}
              disabled={pending}
              aria-label="Log drain enabled"
            />
          </div>
        ) : null}

        <div className="space-y-3">
          <Field>
            <FieldLabel htmlFor="log-drain-type">
              {fields.label('type', 'Sink type')}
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
                <SelectItem value="http">HTTP webhook</SelectItem>
                <SelectItem value="syslog">Syslog</SelectItem>
              </SelectContent>
            </Select>
          </Field>
          <Field>
            <FieldLabel htmlFor="log-drain-target">
              {type === 'http'
                ? fields.label('target_http', 'Endpoint URL')
                : fields.label('target_syslog', 'Syslog address')}
            </FieldLabel>
            <Input
              id="log-drain-target"
              placeholder={
                type === 'http'
                  ? 'https://collector.example.com/ingest'
                  : 'udp://logs.example.com:514 (blank for local)'
              }
              value={target}
              onChange={(e) => {
                setTarget(e.target.value)
              }}
              disabled={pending}
            />
            <FieldDescription>
              {type === 'http'
                ? 'Each batch of log lines is POSTed here as a JSON array.'
                : 'network://host:port, e.g. udp://logs.example.com:514. Leave blank to write to this node’s local syslog daemon.'}
            </FieldDescription>
          </Field>
          {type === 'http' ? (
            <Collapsible>
              <CollapsibleTrigger className="text-sm text-muted-foreground">
                {tp('logDrain.advanced')}
              </CollapsibleTrigger>
              <CollapsiblePanel className="space-y-3 pt-3">
                <Field>
                  <FieldLabel htmlFor="log-drain-header-name">
                    {fields.label('header_name', 'Auth header name')}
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
                    {fields.label('header_value', 'Auth header value')}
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
          <div className="flex items-center gap-2">
            <Button
              type="button"
              size="sm"
              disabled={pending}
              onClick={handleSave}
            >
              <ExternalLinkGlassIcon className="size-5" aria-hidden="true" />
              {setLogDrain.isPending
                ? 'Saving...'
                : existing
                  ? 'Update'
                  : 'Save'}
            </Button>
            {existing ? (
              <Button
                type="button"
                variant="outline"
                size="sm"
                disabled={pending}
                onClick={handleRemove}
              >
                {clearLogDrain.isPending ? 'Removing...' : 'Remove'}
              </Button>
            ) : null}
          </div>
        </div>
      </CardContent>
    </Card>
  )
}
