import { useState } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { MemberEditor } from '@/components/releases/MemberEditor'
import { RunDetail } from '@/components/releases/RunDetail'
import {
  isActiveRun,
  memberBody,
  type MemberChoice,
  type Run,
} from '@/components/releases/types'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { ApiError, readErrorMessage } from '@/lib/apiError'
import { formatDateTime } from '@/lib/formatDate'
import { usePageTitle } from '../hooks/usePageTitle'
import { PageTemplate } from '../components/shell/PageTemplate'
import { DeploymentsSectionTabs } from '../components/shell/SectionTabGroups'
import { fetchAllPages } from '../lib/fetchAllPages'
import { randomId } from '../lib/randomId'

export const Route = createFileRoute('/releases')({
  component: ReleasesPage,
})

interface Group {
  name: string
  apps: string[]
  health_timeout_seconds: number
  last_run: Run | null
}

const POLL_MS = 3000
const BASE = '/api/v1/release-groups'

async function request<T>(url: string, method = 'GET', body?: unknown) {
  const res = await fetch(url, {
    method,
    headers: body
      ? {
          'Content-Type': 'application/json',
          'Idempotency-Key': randomId(),
        }
      : undefined,
    body: body ? JSON.stringify(body) : undefined,
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `release groups failed: ${res.status}`),
    )
  }
  return (res.status === 204 ? null : await res.json()) as T
}

function useGroupAction(onDone?: () => void) {
  const queryClient = useQueryClient()
  return useMutation<
    unknown,
    ApiError,
    { url: string; method: string; body?: unknown }
  >({
    mutationFn: ({ url, method, body }) => request(url, method, body),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: ['release-groups'] })
      onDone?.()
    },
  })
}

function ReleasesPage() {
  const t = useUntypedNamespaceT('releaseGroups')
  usePageTitle(t('title'))
  const [creating, setCreating] = useState(false)
  const groups = useQuery({
    queryKey: ['release-groups'],
    queryFn: async ({ signal }) => {
      const pages = await fetchAllPages<Group[] | null>(
        BASE,
        (body) => body?.length ?? 0,
        'release groups',
        [],
        signal,
      )
      return pages.flatMap((body) => body ?? [])
    },
    refetchInterval: (q) =>
      q.state.data?.some((g) => isActiveRun(g.last_run)) ? POLL_MS : false,
  })

  return (
    <PageTemplate title={t('title')} width="wide">
      <DeploymentsSectionTabs />
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="max-w-prose text-sm text-muted-foreground">{t('help')}</p>
        <Button
          size="sm"
          onClick={() => {
            setCreating(true)
          }}
        >
          {t('new')}
        </Button>
      </div>
      {groups.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {groups.error.message}
        </p>
      ) : null}
      {groups.data?.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('empty')}</p>
      ) : null}
      <ul className="space-y-3">
        {groups.data?.map((g) => (
          <GroupCard key={g.name} group={g} />
        ))}
      </ul>
      {creating ? (
        <NewGroupDialog
          onClose={() => {
            setCreating(false)
          }}
        />
      ) : null}
    </PageTemplate>
  )
}

// A failed run can still have apps on the new image, after a restart or a failed restore.
function canRollBack(run: Run) {
  if (run.status === 'succeeded') return true
  return (
    run.status === 'failed' &&
    run.steps.some(
      (s) =>
        s.status === 'healthy' ||
        s.status === 'deploying' ||
        (s.status === 'failed' && Boolean(s.deployed_image)),
    )
  )
}

function GroupCard({ group }: { group: Group }) {
  const t = useUntypedNamespaceT('releaseGroups')
  const [deploying, setDeploying] = useState(false)
  const [showHistory, setShowHistory] = useState(false)
  const act = useGroupAction()
  const url = `${BASE}/${encodeURIComponent(group.name)}`
  const runs = useQuery({
    queryKey: ['release-groups', group.name, group.last_run?.status],
    queryFn: () => request<Run[]>(`${url}/runs`),
    enabled: showHistory,
  })
  const running = isActiveRun(group.last_run)
  const cancellable =
    group.last_run?.status === 'building' ||
    group.last_run?.status === 'waiting_approval'

  return (
    <li className="space-y-2 rounded-lg border p-4 text-sm">
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="font-medium">{group.name}</h2>
        <span className="text-muted-foreground">
          {group.apps.length > 0 ? group.apps.join(' > ') : t('noApps')}
        </span>
        <span className="ml-auto">
          {group.last_run ? t(`run.${group.last_run.status}`) : t('never')}
        </span>
        {cancellable && group.last_run ? (
          <Button
            size="sm"
            variant="outline"
            disabled={act.isPending}
            onClick={() => {
              act.mutate({
                url: `${url}/runs/${encodeURIComponent(group.last_run?.id ?? '')}/cancel`,
                method: 'POST',
              })
            }}
          >
            {t('cancelRun')}
          </Button>
        ) : null}
        <Button
          size="sm"
          disabled={running || group.apps.length === 0}
          onClick={() => {
            setDeploying(true)
          }}
        >
          {t('deploy')}
        </Button>
        <Button
          size="sm"
          variant="outline"
          aria-expanded={showHistory}
          onClick={() => {
            setShowHistory(!showHistory)
          }}
        >
          {t('history')}
        </Button>
        <Button
          size="sm"
          variant="ghost"
          disabled={act.isPending}
          onClick={() => {
            act.mutate({ url, method: 'DELETE' })
          }}
        >
          {t('delete')}
        </Button>
      </div>
      {group.last_run ? <RunDetail run={group.last_run} /> : null}
      {act.isError ? (
        <p role="alert" className="text-destructive">
          {act.error.message}
        </p>
      ) : null}
      {showHistory ? (
        <ul className="divide-y border-t">
          {runs.data?.map((run) => (
            <li key={run.id} className="space-y-1 py-2">
              <div className="flex flex-wrap items-center gap-2">
                <span>{formatDateTime(new Date(run.created_at))}</span>
                <span>{t(`run.${run.status}`)}</span>
                <span className="text-muted-foreground">{run.actor}</span>
                {canRollBack(run) ? (
                  <Button
                    size="sm"
                    variant="outline"
                    className="ml-auto"
                    disabled={running || act.isPending}
                    onClick={() => {
                      act.mutate({
                        url: `${url}/runs/${encodeURIComponent(run.id)}/rollback`,
                        method: 'POST',
                      })
                    }}
                  >
                    {t('rollback')}
                  </Button>
                ) : null}
              </div>
              <RunDetail run={run} />
            </li>
          ))}
        </ul>
      ) : null}
      {deploying ? (
        <DeployDialog
          group={group}
          onClose={() => {
            setDeploying(false)
          }}
        />
      ) : null}
    </li>
  )
}

function DeployDialog({
  group,
  onClose,
}: {
  group: Group
  onClose: () => void
}) {
  const t = useUntypedNamespaceT('releaseGroups')
  const [choices, setChoices] = useState<Record<string, MemberChoice>>({})
  const act = useGroupAction(onClose)
  const ready = Object.values(choices).some((c) => c.value.trim() !== '')

  return (
    <ModalShell
      open
      title={`${t('deploy')} ${group.name}`}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <form
        className="space-y-3 text-sm"
        onSubmit={(e) => {
          e.preventDefault()
          act.mutate({
            url: `${BASE}/${encodeURIComponent(group.name)}/runs`,
            method: 'POST',
            body: memberBody(choices),
          })
        }}
      >
        {group.apps.map((app) => (
          <MemberEditor
            key={app}
            app={app}
            choice={choices[app] ?? { source: 'image', value: '' }}
            onChange={(next) => {
              setChoices({ ...choices, [app]: next })
            }}
          />
        ))}
        {act.isError ? (
          <p role="alert" className="text-destructive">
            {act.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('cancel')}
          </Button>
          <Button type="submit" disabled={!ready || act.isPending}>
            {t('start')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

function NewGroupDialog({ onClose }: { onClose: () => void }) {
  const t = useUntypedNamespaceT('releaseGroups')
  const [name, setName] = useState('')
  const [apps, setApps] = useState('')
  const act = useGroupAction(onClose)
  const list = apps
    .split(',')
    .map((a) => a.trim())
    .filter(Boolean)

  return (
    <ModalShell
      open
      size="sm"
      title={t('new')}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      <form
        className="space-y-3 text-sm"
        onSubmit={(e) => {
          e.preventDefault()
          act.mutate({
            url: `${BASE}/${encodeURIComponent(name)}`,
            method: 'PUT',
            body: { apps: list },
          })
        }}
      >
        <label className="block space-y-1">
          <span>{t('name')}</span>
          <Input
            value={name}
            onChange={(e) => {
              setName(e.target.value)
            }}
          />
        </label>
        <label className="block space-y-1">
          <span>{t('apps')}</span>
          <Input
            value={apps}
            placeholder="api, worker, web"
            onChange={(e) => {
              setApps(e.target.value)
            }}
          />
        </label>
        {act.isError ? (
          <p role="alert" className="text-destructive">
            {act.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('cancel')}
          </Button>
          <Button
            type="submit"
            disabled={name === '' || list.length === 0 || act.isPending}
          >
            {t('save')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 7303ef011651
