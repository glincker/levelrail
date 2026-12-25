import { useCallback, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { GlobeGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { LoadMore } from '@/components/ui/load-more'
import { Switch } from '@/components/ui/switch'
import { useIsRoot } from '@/hooks/useIsRoot'
import { SettingsSection } from '../settingsKit/SettingsSection'
import {
  useLanNames,
  useLanNamesAction,
  type LanName,
  type LanNameHeld,
  type LanNameNetwork,
  type LanNameState,
  type LanNamesStatus,
} from '../../queries/lanNames'

const POLL_MS = Number(import.meta.env.VITE_LAN_NAMES_POLL_MS ?? 10_000)
const PAGE = 50

const STATE_BADGE: Record<
  LanNameState,
  'success' | 'warning' | 'destructive' | 'info' | 'muted'
> = {
  answering: 'success',
  checking: 'info',
  pending: 'warning',
  conflict: 'destructive',
  no_network: 'warning',
  unsupported: 'muted',
  off: 'muted',
}

type Action = ReturnType<typeof useLanNamesAction>

export default function LanNamesCard({ id }: { id?: string }) {
  const { t } = useTranslation('lanNames')
  const isRoot = useIsRoot()
  const status = useLanNames(isRoot, POLL_MS)
  return (
    <SettingsSection
      id={id}
      icon={<GlobeGlassIcon size="1.2em" />}
      title={t('title')}
      description={t('description')}
      summary={t('description')}
      keywords="mdns bonjour avahi .local lan"
    >
      <div className="space-y-4 px-4 py-3">
        {!isRoot ? (
          <p className="text-sm text-muted-foreground">{t('readOnly')}</p>
        ) : status.isPending ? (
          <p className="text-sm text-muted-foreground" role="status">
            {t('loading')}
          </p>
        ) : status.isError ? (
          <div className="flex flex-wrap items-center gap-3">
            <p className="break-words text-sm text-tone-danger" role="alert">
              {status.error.message}
            </p>
            <Button
              type="button"
              size="sm"
              variant="outline"
              onClick={() => void status.refetch()}
            >
              {t('retry')}
            </Button>
          </div>
        ) : (
          <Panel status={status.data} />
        )}
      </div>
    </SettingsSection>
  )
}

function Panel({ status }: { status: LanNamesStatus }) {
  const { t } = useTranslation('lanNames')
  const act = useLanNamesAction()
  const names = status.names ?? []
  return (
    <>
      <Toggle
        id="lan-names-enabled"
        label={t('enabled')}
        checked={status.enabled}
        disabled={act.isPending}
        onChange={(enabled) => {
          act.mutate({ action: 'update', enabled })
        }}
      />
      {act.isError ? (
        <p className="break-words text-sm text-tone-danger" role="alert">
          {act.error.message}
        </p>
      ) : null}
      {status.enabled ? (
        <>
          <Toggle
            id="lan-names-new-apps"
            label={t('newApps')}
            hint={t('newAppsHint')}
            checked={status.new_apps}
            disabled={act.isPending}
            onChange={(on) => {
              act.mutate({ action: 'update', new_apps: on })
            }}
          />
          <Networks networks={status.networks ?? []} />
        </>
      ) : null}
      {names.length > 0 ? (
        <Names names={names} act={act} />
      ) : status.enabled ? (
        <p className="text-sm text-muted-foreground">{t('noNames')}</p>
      ) : null}
      {status.enabled ? (
        <>
          <Candidates candidates={status.candidates ?? []} act={act} />
          <Guarded apps={status.guarded ?? []} />
        </>
      ) : null}
      {names.length > 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('httpsNote')}{' '}
          <Link
            to="/domains/certificates"
            className="text-foreground underline underline-offset-2"
          >
            {t('httpsLink')}
          </Link>
        </p>
      ) : null}
    </>
  )
}

function Toggle({
  id,
  label,
  hint,
  checked,
  disabled,
  onChange,
}: {
  id: string
  label: string
  hint?: string
  checked: boolean
  disabled: boolean
  onChange: (on: boolean) => void
}) {
  return (
    <div className="flex items-center justify-between gap-4">
      <div className="space-y-0.5">
        <Label htmlFor={id}>{label}</Label>
        {hint ? (
          <p id={`${id}-hint`} className="text-sm text-muted-foreground">
            {hint}
          </p>
        ) : null}
      </div>
      <Switch
        id={id}
        aria-describedby={hint ? `${id}-hint` : undefined}
        checked={checked}
        disabled={disabled}
        onCheckedChange={onChange}
      />
    </div>
  )
}

function Networks({ networks }: { networks: LanNameNetwork[] }) {
  const { t } = useTranslation('lanNames')
  if (networks.length === 0) {
    return <p className="text-sm text-tone-warning">{t('noNetwork')}</p>
  }
  return (
    <ul aria-label={t('networks')} className="flex flex-wrap gap-2">
      {networks.map((n) => (
        <li key={n.interface} className="max-w-full space-y-1">
          <Badge variant={n.error ? 'destructive' : 'outline'}>
            <span>{n.interface}</span>
            <span className="font-mono">{n.address}</span>
          </Badge>
          {n.error ? (
            <p className="break-words text-sm text-tone-danger">{n.error}</p>
          ) : null}
        </li>
      ))}
    </ul>
  )
}

function usePage<T>(all: T[]) {
  const [shown, setShown] = useState(PAGE)
  const more = useCallback(() => {
    setShown((n) => n + PAGE)
  }, [])
  const rows = all.slice(0, shown)
  return {
    rows,
    footer: (
      <LoadMore
        loaded={rows.length}
        total={all.length}
        loading={false}
        onLoadMore={more}
      />
    ),
  }
}

function Names({ names, act }: { names: LanName[]; act: Action }) {
  const { t } = useTranslation('lanNames')
  const { rows, footer } = usePage(names)
  return (
    <div>
      <ul
        aria-label={t('names')}
        className="divide-y divide-border rounded-md border border-border"
      >
        {rows.map((n) => (
          <li
            key={n.name}
            className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2"
          >
            <a
              href={n.url}
              target="_blank"
              rel="noreferrer"
              className="break-all font-mono text-sm underline-offset-2 hover:underline"
            >
              {n.name}
            </a>
            {n.app ? (
              <Link
                to="/apps/$name/domains"
                params={{ name: n.app }}
                className="break-all text-sm text-muted-foreground underline-offset-2 hover:underline"
              >
                {n.app}
              </Link>
            ) : (
              <span className="text-sm text-muted-foreground">
                {t('dashboard')}
              </span>
            )}
            <span className="ml-auto flex items-center gap-2">
              <Badge variant={STATE_BADGE[n.state]}>
                {t(`state.${n.state}`)}
              </Badge>
              {n.state === 'pending' ? (
                <Button
                  type="button"
                  size="sm"
                  disabled={act.isPending}
                  aria-label={t('allowName', { name: n.name })}
                  onClick={() => {
                    act.mutate({
                      action: 'approve',
                      names: [{ name: n.name, app: n.app }],
                    })
                  }}
                >
                  {t('allow')}
                </Button>
              ) : null}
            </span>
            <StateHelp name={n} />
          </li>
        ))}
      </ul>
      {footer}
    </div>
  )
}

function StateHelp({ name }: { name: LanName }) {
  const { t } = useTranslation('lanNames')
  if (name.state === 'conflict') {
    return (
      <p className="w-full text-sm text-tone-danger">
        {t('help.conflict', { address: name.holder ?? '' })}
      </p>
    )
  }
  if (name.state === 'pending' || name.state === 'unsupported') {
    return (
      <p className="w-full text-sm text-muted-foreground">
        {t(`help.${name.state}`)}
      </p>
    )
  }
  return null
}

function Candidates({
  candidates,
  act,
}: {
  candidates: LanNameHeld[]
  act: Action
}) {
  const { t } = useTranslation('lanNames')
  const { rows, footer } = usePage(candidates)
  if (candidates.length === 0) return null
  return (
    <div className="space-y-2">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-sm font-medium">{t('without')}</p>
        {candidates.length > 1 ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={act.isPending}
            onClick={() => {
              act.mutate({ action: 'add', names: candidates })
            }}
          >
            {t('addAll', { total: candidates.length })}
          </Button>
        ) : null}
      </div>
      <ul className="divide-y divide-border rounded-md border border-border">
        {rows.map((c) => (
          <li
            key={c.app}
            className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2"
          >
            <span className="break-all text-sm">{c.app}</span>
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="ml-auto"
              disabled={act.isPending}
              onClick={() => {
                act.mutate({ action: 'add', names: [c] })
              }}
            >
              {t('add', { name: c.name })}
            </Button>
          </li>
        ))}
      </ul>
      {footer}
      <p className="text-sm text-muted-foreground">{t('addNote')}</p>
    </div>
  )
}

function Guarded({ apps }: { apps: LanNameHeld[] }) {
  const { t } = useTranslation('lanNames')
  const { rows, footer } = usePage(apps)
  if (apps.length === 0) return null
  return (
    <div className="space-y-2">
      <p className="text-sm font-medium">{t('guarded')}</p>
      <ul className="divide-y divide-border rounded-md border border-border">
        {rows.map((c) => (
          <li key={c.app} className="px-3 py-2">
            <Link
              to="/apps/$name/domains"
              params={{ name: c.app }}
              className="break-all text-sm underline-offset-2 hover:underline"
            >
              {c.app}
            </Link>
          </li>
        ))}
      </ul>
      {footer}
      <p className="text-sm text-muted-foreground">{t('guardedHint')}</p>
    </div>
  )
}

// ref: b639e98f334e
