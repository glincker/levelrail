import { LoadError } from '@/components/LoadError'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ArrowUpGlassIcon,
  FileTextGlassIcon,
  FolderGlassIcon,
} from '@thesvg/ui-react'
import { Skeleton } from '@/components/ui/skeleton'
import { parentPath } from '@/lib/gitWriteback'
import {
  writebackTreeQueryOptions,
  type WritebackSource,
} from '@/queries/gitWriteback'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ClipReveal } from '@/components/ui/ClipReveal'

const ROW =
  'flex w-full items-center gap-2 rounded-md px-2 py-1 text-left text-sm hover:bg-muted focus-visible:outline-2 focus-visible:outline-offset-1'

export function WritebackTree({
  owner,
  repo,
  source,
  dir,
  selected,
  onDir,
  onFile,
}: Readonly<{
  owner: string
  repo: string
  source: WritebackSource
  dir: string
  selected: string
  onDir: (path: string) => void
  onFile: (path: string) => void
}>) {
  const { t } = useTranslation('gitWriteback', { keyPrefix: 'tree' })
  const tree = useQuery(writebackTreeQueryOptions(owner, repo, '', dir, source))

  let body: React.ReactNode
  if (tree.isLoading) {
    body = <Skeleton className="h-32 w-full" aria-label={t('loading')} />
  } else if (tree.isError) {
    body = <LoadError error={tree.error} onRetry={() => void tree.refetch()} />
  } else if ((tree.data ?? []).length === 0) {
    body = <p className="px-2 text-xs text-muted-foreground">{t('empty')}</p>
  } else {
    const entries = [...(tree.data ?? [])].sort((a, b) =>
      a.type === b.type
        ? a.path.localeCompare(b.path)
        : a.type === 'dir'
          ? -1
          : 1,
    )
    body = (
      <ul className="space-y-0.5">
        {entries.map((e) => {
          const name = e.path.slice(e.path.lastIndexOf('/') + 1)
          const isDir = e.type === 'dir'
          return (
            <li key={e.path}>
              <button
                type="button"
                className={ROW}
                aria-label={t('open', { name })}
                aria-current={e.path === selected ? 'true' : undefined}
                onClick={() => (isDir ? onDir(e.path) : onFile(e.path))}
              >
                {isDir ? (
                  <FolderGlassIcon aria-hidden="true" className="size-4" />
                ) : (
                  <FileTextGlassIcon aria-hidden="true" className="size-4" />
                )}
                <span className="truncate">
                  <ClipReveal text={name} />
                  {name}
                </span>
              </button>
            </li>
          )
        })}
      </ul>
    )
  }

  return (
    <nav aria-label={t('label')} className="space-y-1">
      <TruncatedText
        as="p"
        text={dir || t('root')}
        className="truncate px-2 font-mono text-xs text-muted-foreground"
      />
      {dir ? (
        <button
          type="button"
          className={ROW}
          onClick={() => onDir(parentPath(dir))}
        >
          <ArrowUpGlassIcon aria-hidden="true" className="size-4" />
          {t('up')}
        </button>
      ) : null}
      {body}
    </nav>
  )
}
