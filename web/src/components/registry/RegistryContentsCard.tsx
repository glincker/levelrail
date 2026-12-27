import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { CopyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { toast } from '@/components/ui/toast'
import { copyText } from '@/lib/clipboard'
import {
  useRegistryRepositoriesOptional,
  useRegistryTagsOptional,
} from '../../queries/registryCatalog'

// A filter only earns its space once the list scrolls.
const FILTER_ABOVE = 8

function LoadError({
  message,
  onRetry,
}: {
  message: string
  onRetry: () => void
}) {
  const { t } = useTranslation('buildCenter')
  return (
    <div role="alert" className="flex flex-wrap items-center gap-3 text-sm">
      <span className="text-destructive">{message}</span>
      <Button type="button" variant="outline" size="sm" onClick={onRetry}>
        {t('retry')}
      </Button>
    </div>
  )
}

function Tags({ host, repository }: { host: string; repository: string }) {
  const { t } = useTranslation('buildCenter')
  const tags = useRegistryTagsOptional(repository)

  function copy(tag: string) {
    const ref = `${host}/${repository}:${tag}`
    void copyText(ref).then((ok) => {
      toast.add(
        ok
          ? { title: t('registryContents.copied', { ref }), type: 'success' }
          : { title: t('registryContents.copyFailed'), type: 'error' },
      )
    })
  }

  if (tags.isPending) return <ListSkeleton rows={2} />
  if (tags.isError) {
    return (
      <LoadError
        message={tags.error.message}
        onRetry={() => {
          void tags.refetch()
        }}
      />
    )
  }
  if (tags.data.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">
        {t('registryContents.noTags')}
      </p>
    )
  }
  return (
    <ul className="space-y-1">
      {tags.data.map((tag) => (
        <li key={tag} className="flex items-center gap-2">
          <code className="min-w-0 flex-1 text-xs break-all">{tag}</code>
          <Button
            variant="outline"
            size="sm"
            nativeButton={false}
            aria-label={t('registryContents.deployLabel', { tag })}
            render={
              <Link
                to="/apps/new"
                search={{ deploy: '1', image: `${host}/${repository}:${tag}` }}
              />
            }
          >
            {t('registryContents.deploy')}
          </Button>
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            aria-label={t('registryContents.copy', { tag })}
            onClick={() => {
              copy(tag)
            }}
          >
            <CopyGlassIcon className="size-4.5" aria-hidden="true" />
          </Button>
        </li>
      ))}
    </ul>
  )
}

// What the built-in registry holds, so a pull reference need not be typed by hand.
export function RegistryContentsCard({ host }: { host: string }) {
  const { t } = useTranslation('buildCenter')
  const repos = useRegistryRepositoriesOptional(true)
  const [selected, setSelected] = useState<string | null>(null)
  const [query, setQuery] = useState('')
  const needle = query.trim().toLowerCase()
  const shown = (repos.data ?? []).filter((r) =>
    r.toLowerCase().includes(needle),
  )

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('registryContents.title')}</CardTitle>
      </CardHeader>
      <CardContent>
        {repos.isPending ? <ListSkeleton rows={3} /> : null}
        {repos.isError ? (
          <LoadError
            message={repos.error.message}
            onRetry={() => {
              void repos.refetch()
            }}
          />
        ) : null}
        {repos.data && repos.data.length === 0 ? (
          <p className="text-sm text-muted-foreground">
            {t('registryContents.empty')}
          </p>
        ) : null}
        {repos.data && repos.data.length > FILTER_ABOVE ? (
          <Input
            type="search"
            className="mb-2 h-8 w-full sm:w-64"
            aria-label={t('registryContents.filter')}
            placeholder={t('registryContents.filter')}
            value={query}
            onChange={(e) => {
              setQuery(e.target.value)
            }}
          />
        ) : null}
        {repos.data && repos.data.length > 0 && shown.length === 0 ? (
          <p className="text-sm text-muted-foreground" role="status">
            {t('registryContents.noMatch')}
          </p>
        ) : null}
        {shown.length > 0 ? (
          <ul className="max-h-96 divide-y divide-border overflow-y-auto">
            {shown.map((repo) => (
              <li key={repo} className="py-1">
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  aria-expanded={selected === repo}
                  className="h-auto max-w-full justify-start font-mono break-all whitespace-normal"
                  onClick={() => {
                    setSelected(selected === repo ? null : repo)
                  }}
                >
                  {repo}
                </Button>
                {selected === repo ? (
                  <div className="pl-4">
                    <Tags host={host} repository={repo} />
                  </div>
                ) : null}
              </li>
            ))}
          </ul>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: 9234b3301e9b
