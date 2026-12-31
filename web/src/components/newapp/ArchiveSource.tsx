import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { ApiError, readErrorMessage } from '@/lib/apiError'

interface Config {
  kind: 'url' | 'release'
  url: string
  sha256: string
  repo: string
  asset: string
  build_type: string
}

type Stored = Partial<Config> & {
  configured: boolean
  last_version: string
  last_error: string
}

const EMPTY: Config = {
  kind: 'release',
  url: '',
  sha256: '',
  repo: '',
  asset: '',
  build_type: 'dockerfile',
}

async function request(path: string, method = 'GET', body?: unknown) {
  const res = await fetch(path, {
    method,
    headers: body ? { 'Content-Type': 'application/json' } : undefined,
    body: body ? JSON.stringify(body) : undefined,
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `archive source failed: ${res.status}`),
    )
  }
  return res.status === 204 ? null : ((await res.json()) as unknown)
}

export function ArchiveSource({ appName }: { appName: string }) {
  const t = useUntypedNamespaceT('archiveSource')
  const queryClient = useQueryClient()
  const path = `/api/v1/apps/${encodeURIComponent(appName)}/archive-source`
  const queryKey = ['archive-source', appName]
  const stored = useQuery({
    queryKey,
    queryFn: async () => (await request(path)) as Stored,
    retry: false,
  })
  const [draft, setDraft] = useState<Config | null>(null)
  const saved: Config = {
    ...EMPTY,
    ...(stored.data?.configured ? stored.data : {}),
  }
  const form = draft ?? saved
  const act = useMutation<unknown, ApiError, 'save' | 'deploy' | 'remove'>({
    mutationFn: (action) => {
      if (action === 'save') return request(path, 'PUT', form)
      if (action === 'remove') return request(path, 'DELETE')
      return request(`${path}/deploy`, 'POST')
    },
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey })
      setDraft(null)
    },
  })
  const field = (key: 'url' | 'sha256' | 'repo' | 'asset', label: string) => (
    <label className="block space-y-1">
      <span>{label}</span>
      <Input
        value={form[key]}
        onChange={(e) => {
          setDraft({ ...form, [key]: e.target.value })
        }}
      />
    </label>
  )

  return (
    <details
      className="rounded-lg border p-4 text-sm"
      open={stored.data?.configured}
    >
      <summary className="cursor-pointer font-medium">{t('title')}</summary>
      <form
        className="mt-3 max-w-xl space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          act.mutate('save')
        }}
      >
        <p className="text-muted-foreground">{t('help')}</p>
        {stored.isError && !stored.data ? (
          <LoadError
            error={stored.error}
            onRetry={() => void stored.refetch()}
          />
        ) : null}
        <label className="block space-y-1">
          <span>{t('kind')}</span>
          <select
            className="w-full rounded-md border bg-background px-2 py-1.5"
            value={form.kind}
            onChange={(e) => {
              setDraft({
                ...form,
                kind: e.target.value === 'url' ? 'url' : 'release',
              })
            }}
          >
            <option value="release">{t('release')}</option>
            <option value="url">{t('url')}</option>
          </select>
        </label>
        {form.kind === 'url' ? (
          <>
            {field('url', t('urlField'))}
            {field('sha256', t('sha256'))}
          </>
        ) : (
          <>
            {field('repo', t('repo'))}
            {field('asset', t('asset'))}
          </>
        )}
        <label className="block space-y-1">
          <span>{t('build')}</span>
          <select
            className="w-full rounded-md border bg-background px-2 py-1.5"
            value={form.build_type}
            onChange={(e) => {
              setDraft({ ...form, build_type: e.target.value })
            }}
          >
            <option value="dockerfile">dockerfile</option>
            <option value="railpack">railpack</option>
            <option value="static">static</option>
          </select>
        </label>
        <div className="flex flex-wrap gap-2">
          <Button type="submit" size="sm" disabled={act.isPending}>
            {t('save')}
          </Button>
          {stored.data?.configured ? (
            <>
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={act.isPending}
                onClick={() => {
                  act.mutate('deploy')
                }}
              >
                {t('deploy')}
              </Button>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                disabled={act.isPending}
                onClick={() => {
                  act.mutate('remove')
                }}
              >
                {t('remove')}
              </Button>
            </>
          ) : null}
        </div>
        <div aria-live="polite">
          {stored.data?.last_version ? (
            <p>{t('last', { version: stored.data.last_version })}</p>
          ) : null}
          {act.isSuccess && act.variables === 'deploy' ? (
            <p>{t('started')}</p>
          ) : null}
          {act.isError || stored.data?.last_error ? (
            <p className="text-destructive">
              {act.error?.message ?? stored.data?.last_error}
            </p>
          ) : null}
        </div>
      </form>
    </details>
  )
}

// ref: 4b02e045e525
