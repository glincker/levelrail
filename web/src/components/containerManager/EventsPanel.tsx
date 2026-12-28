import { useState } from 'react'
import { PauseGlassIcon, PlayGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useDockerEvents, type DockerEvent } from '@/hooks/useDockerEvents'
import { useIsRoot } from '@/hooks/useIsRoot'
import { useNodeListOptional } from '@/queries/nodes'
import { formatTime } from '@/lib/formatDate'
import { LoadError } from '../LoadError'
import { TruncatedText } from '@/components/ui/TruncatedText'

const BAD_ACTIONS = new Set(['die', 'oom', 'kill'])

// Every ordinary stop starts with a kill signal, so that kill is no warning. Events are newest first.
function isWarning(events: DockerEvent[], index: number): boolean {
  const ev = events[index]
  if (!ev) return false
  if (ev.action !== 'kill') return BAD_ACTIONS.has(ev.action)
  for (let i = index - 1; i >= 0; i--) {
    const newer = events[i]
    if (newer?.name !== ev.name) continue
    if (newer.action === 'stop') return false
    if (newer.action === 'start') break
  }
  return true
}

export function EventsPanel() {
  const t = useUntypedNamespaceT('containerManager')
  const isRoot = useIsRoot()
  const [app, setApp] = useState('')
  const [node, setNode] = useState('')
  const nodes = useNodeListOptional()
  const feed = useDockerEvents(app, node, isRoot)

  if (!isRoot) {
    return (
      <Alert>
        <AlertDescription>{t('events.rootOnly')}</AlertDescription>
      </Alert>
    )
  }

  return (
    <section className="space-y-3" aria-label={t('events.title')}>
      <div className="flex flex-wrap items-end gap-3">
        <div className="space-y-1">
          <Label htmlFor="cm-events-app">{t('events.filterApp')}</Label>
          <Input
            id="cm-events-app"
            className="w-44"
            value={app}
            placeholder={t('events.anyApp')}
            onChange={(e) => setApp(e.target.value.trim())}
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor="cm-events-node">{t('events.filterNode')}</Label>
          <NativeSelect
            id="cm-events-node"
            className="w-44"
            value={node}
            onChange={(e) => setNode(e.target.value)}
          >
            <option value="">{t('events.thisNode')}</option>
            {(nodes.data ?? []).map((n) => (
              <option key={n.id} value={n.name}>
                {n.name}
              </option>
            ))}
          </NativeSelect>
        </div>
        <Button
          type="button"
          variant="outline"
          onClick={feed.paused ? feed.resume : feed.pause}
        >
          {feed.paused ? (
            <PlayGlassIcon size="1.4em" />
          ) : (
            <PauseGlassIcon size="1.4em" />
          )}
          {feed.paused ? t('events.resume') : t('events.pause')}
        </Button>
        <Badge variant={feed.state === 'open' ? 'success' : 'muted'}>
          {t(`events.state.${feed.state}`)}
        </Badge>
      </div>
      {feed.events.length === 0 && feed.state === 'error' ? (
        <LoadError
          error={new Error(t('events.state.error'))}
          onRetry={feed.reconnect}
        />
      ) : feed.events.length === 0 ? (
        <p className="text-sm text-muted-foreground" role="status">
          {t('events.empty')}
        </p>
      ) : (
        <ul
          className="divide-y rounded-lg border text-sm"
          aria-live="off"
          aria-label={t('events.title')}
        >
          {feed.events.map((ev, index) => (
            <li
              key={ev.id}
              className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-1.5"
            >
              <time className="font-mono text-xs text-muted-foreground">
                {formatTime(ev.time)}
              </time>
              <Badge
                variant={isWarning(feed.events, index) ? 'warning' : 'outline'}
              >
                {ev.action}
              </Badge>
              <TruncatedText
                as="span"
                text={ev.name}
                className="truncate font-medium"
              />
              {ev.app ? (
                <span className="text-muted-foreground">{ev.app}</span>
              ) : null}
              {ev.node ? (
                <span className="text-muted-foreground">{ev.node}</span>
              ) : null}
              {ev.exit_code !== undefined ? (
                <span className="font-mono text-xs">
                  {t('events.exitCode', { code: ev.exit_code })}
                </span>
              ) : null}
              {ev.dropped ? (
                <span className="text-xs text-muted-foreground">
                  {t('events.dropped', { count: ev.dropped })}
                </span>
              ) : null}
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

// ref: 98b5c6d95c4f
