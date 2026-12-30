import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { ApiError, readErrorMessage } from '../lib/apiError'
import { LoadError } from './LoadError'
import { CronPreview } from './CronPreview'
import { parseCron } from '../lib/cronNext'

type ServiceUpdate = {
  service: string
  image: string
  available: boolean
  latest_tag?: string
  next_major_tag?: string
  digest_moved?: boolean
  changelog_url?: string
  skipped?: string
}

type UpdatePolicy = {
  auto: boolean
  window_cron?: string
  window_minutes?: number
  last_result?: string
}

export type ComposeUpdates = {
  revision: number
  git_managed?: boolean
  services: ServiceUpdate[]
  policy: UpdatePolicy
}

async function send<T>(url: string, method: string, body?: unknown) {
  const res = await fetch(url, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : undefined,
    body: body ? JSON.stringify(body) : undefined,
  })
  if (!res.ok) {
    throw new ApiError(res.status, await readErrorMessage(res, res.statusText))
  }
  return (await res.json()) as T
}

function PolicyForm({ url, policy }: { url: string; policy: UpdatePolicy }) {
  const { t } = useTranslation('compose')
  const [auto, setAuto] = useState(policy.auto)
  const [cron, setCron] = useState(policy.window_cron ?? '')
  const [minutes, setMinutes] = useState(String(policy.window_minutes || ''))
  // Empty means no window.
  const badCron = cron.trim() !== '' && parseCron(cron) === null
  const save = useMutation({
    mutationFn: () => {
      // A hidden invalid draft falls back to the saved window.
      const window = badCron ? (policy.window_cron ?? '') : cron.trim()
      return send<UpdatePolicy>(`${url}/policy`, 'PUT', {
        auto,
        window_cron: window,
        window_minutes: window ? Number(minutes) : 0,
      })
    },
    onSuccess: () => toast.add({ title: t('updates.saved'), type: 'success' }),
    onError: (err) => toast.add({ title: err.message, type: 'error' }),
  })
  return (
    <div className="flex flex-wrap items-end gap-3 border-t border-border pt-3 text-sm">
      <label className="flex items-center gap-2">
        <Checkbox
          checked={auto}
          onCheckedChange={(on) => setAuto(on === true)}
        />
        {t('updates.auto')}
      </label>
      {auto ? (
        <>
          <label className="grid gap-1">
            {t('updates.windowCron')}
            <Input
              value={cron}
              placeholder="0 3 * * *"
              aria-invalid={badCron}
              onChange={(e) => setCron(e.target.value)}
            />
          </label>
          <label className="grid gap-1">
            {t('updates.windowMinutes')}
            <Input
              type="number"
              min={1}
              value={minutes}
              onChange={(e) => setMinutes(e.target.value)}
            />
          </label>
          {/* The server reads this window in UTC. */}
          {cron.trim() !== '' ? (
            <div className="w-full">
              <CronPreview cron={cron} timezone="UTC" />
            </div>
          ) : null}
        </>
      ) : null}
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={save.isPending || (auto && badCron)}
        onClick={() => save.mutate()}
      >
        {t('updates.save')}
      </Button>
      {policy.last_result ? (
        <span className="text-muted-foreground">
          {t('updates.lastRun', { result: policy.last_result })}
        </span>
      ) : null}
    </div>
  )
}

// Registries are only asked when the operator presses Check.
export function ComposeUpdatesCard({ appId }: { appId: string }) {
  const { t } = useTranslation('compose')
  const queryClient = useQueryClient()
  const [skip, setSkip] = useState<ReadonlySet<string>>(new Set())
  const url = `/api/v1/apps/${encodeURIComponent(appId)}/compose/updates`
  const check = useQuery({
    queryKey: ['composeUpdates', appId, url],
    queryFn: () => send<ComposeUpdates>(url, 'GET'),
    enabled: false,
  })
  const data = check.data
  const available = data?.services.filter((s) => s.available) ?? []
  const picked = available.filter((s) => !skip.has(s.service))
  const apply = useMutation({
    mutationFn: () =>
      send<{ status?: string; message?: string }>(`${url}/apply`, 'POST', {
        services: picked.map((s) => s.service),
        revision: data?.revision,
      }),
    onSuccess: (res) => {
      toast.add({
        title:
          res.status === 'held' ? (res.message ?? '') : t('updates.applied'),
        type: 'success',
      })
      void queryClient.invalidateQueries()
      void check.refetch()
    },
    onError: (err) => toast.add({ title: err.message, type: 'error' }),
  })

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('updates.title')}</CardTitle>
        <CardDescription>{t('updates.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={check.isFetching}
            onClick={() => void check.refetch()}
          >
            {check.isFetching ? t('updates.checking') : t('updates.check')}
          </Button>
          {picked.length > 0 ? (
            <Button
              type="button"
              size="sm"
              disabled={apply.isPending}
              onClick={() => apply.mutate()}
            >
              {t('updates.apply', { n: picked.length })}
            </Button>
          ) : null}
        </div>
        {check.isError ? (
          <LoadError
            title={t('updates.title')}
            error={check.error}
            onRetry={() => void check.refetch()}
          />
        ) : null}
        {data?.git_managed ? (
          <p className="text-sm text-muted-foreground">
            {t('updates.gitManaged')}
          </p>
        ) : null}
        {data ? (
          <ul className="space-y-2 text-sm">
            {data.services.map((s) => (
              <li key={s.service} className="flex flex-wrap items-center gap-2">
                <label className="flex items-center gap-2 font-medium">
                  <Checkbox
                    disabled={!s.available}
                    checked={s.available && !skip.has(s.service)}
                    onCheckedChange={(on) => {
                      setSkip((cur) => {
                        const next = new Set(cur)
                        if (on === true) next.delete(s.service)
                        else next.add(s.service)
                        return next
                      })
                    }}
                  />
                  {s.service}
                </label>
                <code className="break-all text-muted-foreground">
                  {s.image}
                </code>
                <Badge variant={s.available ? 'default' : 'outline'}>
                  {s.skipped
                    ? t('updates.notChecked', { reason: s.skipped })
                    : s.latest_tag
                      ? t('updates.newTag', { tag: s.latest_tag })
                      : s.digest_moved
                        ? t('updates.newImage')
                        : t('updates.current')}
                </Badge>
                {s.next_major_tag ? (
                  <Badge variant="outline">
                    {t('updates.nextMajor', { tag: s.next_major_tag })}
                  </Badge>
                ) : null}
                {s.changelog_url ? (
                  <a
                    className="underline"
                    href={s.changelog_url}
                    target="_blank"
                    rel="noreferrer"
                  >
                    {t('updates.changelog')}
                  </a>
                ) : null}
              </li>
            ))}
          </ul>
        ) : null}
        {data ? <PolicyForm url={url} policy={data.policy} /> : null}
      </CardContent>
    </Card>
  )
}

// ref: e5144ff9cc78
