import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { ApiError, readErrorMessage } from '../lib/apiError'

type CloneName = { service: string; from: string; to?: string }
export type DatabaseLinkPlan = {
  service: string
  env_var: string
  database_name: string
  action: 'relink' | 'skip' | 'keep' | 'reachable_over_mesh' | 'move_database'
}

export type ComposeClonePlan = {
  volumes: CloneName[]
  domains: CloneName[]
  services: CloneName[]
  blockers?: string[]
  warnings?: string[]
  variables?: string[]
  database_links?: DatabaseLinkPlan[]
}

type CloneResult = { app_id?: string; status?: string; message?: string }

async function send<T>(url: string, init?: RequestInit) {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(res.status, await readErrorMessage(res, res.statusText))
  }
  return (await res.json()) as T
}

export function DatabaseLinkList({ links }: { links?: DatabaseLinkPlan[] }) {
  const { t } = useTranslation('compose')
  if (!links?.length) return null
  return (
    <div>
      <p className="font-medium">{t('dbLinks.title')}</p>
      <ul className="text-muted-foreground">
        {links.map((l) => (
          <li
            key={`${l.service}/${l.env_var}`}
            className={
              l.action === 'move_database'
                ? 'break-all text-destructive'
                : 'break-all'
            }
          >
            {l.service} {l.env_var} {'->'} {l.database_name}:{' '}
            {t(`dbLinks.action.${l.action}`)}
          </li>
        ))}
      </ul>
    </div>
  )
}

function PlanList({ title, names }: { title: string; names: CloneName[] }) {
  const { t } = useTranslation('compose')
  if (names.length === 0) return null
  return (
    <div>
      <p className="font-medium">{title}</p>
      <ul className="text-muted-foreground">
        {names.map((n) => (
          <li key={n.from} className="break-all">
            {n.from} {'->'} {n.to ?? t('clone.dropped')}
          </li>
        ))}
      </ul>
    </div>
  )
}

export function ComposeCloneDialog({ appId }: { appId: string }) {
  const { t } = useTranslation('compose')
  const queryClient = useQueryClient()
  const [open, setOpen] = useState(false)
  const [name, setName] = useState('')
  const [suffix, setSuffix] = useState('')
  const [secrets, setSecrets] = useState(false)
  const [data, setData] = useState(false)
  const [relink, setRelink] = useState(false)
  const base = `/api/v1/apps/${encodeURIComponent(appId)}/compose/clone`
  const request = {
    new_name: name.trim(),
    domains: suffix.trim() ? 'suffix' : 'none',
    domain_suffix: suffix.trim(),
    copy_secrets: secrets,
    copy_data: data,
    relink_databases: relink,
  }
  const preview = useMutation({
    mutationFn: () =>
      send<ComposeClonePlan>(
        `${base}/preview?${new URLSearchParams(
          Object.entries(request).map(([k, v]) => [k, String(v)]),
        ).toString()}`,
      ),
  })
  const clone = useMutation({
    mutationFn: () =>
      send<CloneResult>(base, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(request),
      }),
    onSuccess: (res) => {
      if (res.status === 'held') {
        toast.add({ title: res.message ?? '', type: 'success' })
        setOpen(false)
      }
      void queryClient.invalidateQueries()
    },
  })
  const plan = preview.data
  const error = clone.error ?? preview.error
  // A changed field makes the shown plan stale.
  const edited = () => {
    preview.reset()
    clone.reset()
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => {
        setOpen(next)
        if (!next) edited()
      }}
      keepOpenOnOutsidePress
      size="md"
      title={t('clone.title', { app: appId })}
      subtitle={t('clone.description')}
      trigger={
        <Button type="button" size="sm" variant="outline">
          {t('clone.open')}
        </Button>
      }
    >
      <div className="space-y-3 text-sm">
        <label className="grid gap-1">
          {t('clone.name')}
          <Input
            value={name}
            onChange={(e) => {
              setName(e.target.value)
              edited()
            }}
          />
        </label>
        <label className="grid gap-1">
          {t('clone.suffix')}
          <Input
            value={suffix}
            placeholder="staging"
            onChange={(e) => {
              setSuffix(e.target.value)
              edited()
            }}
          />
        </label>
        <label className="flex items-center gap-2">
          <Checkbox
            checked={secrets}
            onCheckedChange={(on) => {
              setSecrets(on === true)
              edited()
            }}
          />
          {t('clone.copySecrets')}
        </label>
        <label className="flex items-center gap-2">
          <Checkbox
            checked={data}
            onCheckedChange={(on) => {
              setData(on === true)
              edited()
            }}
          />
          {t('clone.copyData')}
        </label>
        <label className="flex items-center gap-2">
          <Checkbox
            checked={relink}
            onCheckedChange={(on) => {
              setRelink(on === true)
              edited()
            }}
          />
          {t('dbLinks.relink')}
        </label>
        {plan ? (
          <div className="space-y-2">
            <PlanList title={t('clone.services')} names={plan.services} />
            <PlanList title={t('clone.volumes')} names={plan.volumes} />
            <PlanList title={t('clone.domains')} names={plan.domains} />
            {relink ? <DatabaseLinkList links={plan.database_links} /> : null}
            {plan.variables?.length && !secrets ? (
              <p className="text-muted-foreground">
                {t('clone.variablesLeft', {
                  names: plan.variables.join(', '),
                })}
              </p>
            ) : null}
            {plan.warnings?.map((w) => (
              <p key={w} className="text-muted-foreground">
                {w}
              </p>
            ))}
            {plan.blockers?.map((b) => (
              <p key={b} className="text-destructive">
                {b}
              </p>
            ))}
          </div>
        ) : null}
        {error ? (
          <p role="alert" className="text-destructive">
            {error.message}
          </p>
        ) : null}
        {clone.data?.app_id && clone.data.status !== 'held' ? (
          <p>
            <Link
              className="underline"
              to="/apps/$name"
              params={{ name: clone.data.app_id }}
            >
              {t('clone.done', { app: clone.data.app_id })}
            </Link>
          </p>
        ) : null}
      </div>
      <ModalFooter>
        <Button
          type="button"
          variant="outline"
          disabled={!request.new_name || preview.isPending}
          onClick={() => preview.mutate()}
        >
          {t('clone.preview')}
        </Button>
        <Button
          type="button"
          disabled={
            !plan || !!plan.blockers?.length || clone.isPending || !!clone.data
          }
          onClick={() => clone.mutate()}
        >
          {clone.isPending ? t('clone.cloning') : t('clone.submit')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}

// ref: 999462482255
