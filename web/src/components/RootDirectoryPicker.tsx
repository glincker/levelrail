import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ArrowUpGlassIcon,
  ChevronRightGlassIcon,
  FolderGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { matchesText } from '@/lib/textMatch'
import { writebackTreeQueryOptions } from '../queries/gitWriteback'
import { gitSettingsPath } from '../lib/gitAccounts'
import { gitRepoWebUrl } from '../lib/gitRepoWebUrl'

// The file tree route reads through the GitHub App, so only github.com repos can be browsed.
function githubRepo(repoUrl: string): { owner: string; repo: string } | null {
  const web = gitRepoWebUrl(repoUrl)
  if (!web) return null
  const url = new URL(web)
  const [owner, repo, ...rest] = url.pathname.slice(1).split('/')
  if (url.host !== 'github.com' || !owner || !repo || rest.length > 0) {
    return null
  }
  return { owner, repo }
}

function parentOf(path: string): string {
  return path.split('/').slice(0, -1).join('/')
}

export function RootDirectoryPicker({
  repoUrl,
  branch,
  value,
  disabled,
  onChange,
}: Readonly<{
  repoUrl: string
  branch: string
  value: string
  disabled?: boolean
  onChange: (directory: string) => void
}>) {
  const { t } = useTranslation('gitBuild')
  const [open, setOpen] = useState(false)
  const [path, setPath] = useState('')
  const [search, setSearch] = useState('')
  const target = githubRepo(repoUrl)
  const tree = useQuery({
    ...writebackTreeQueryOptions(
      target?.owner ?? '',
      target?.repo ?? '',
      branch,
      path,
    ),
    enabled: open && target !== null,
  })

  if (!target) return null

  function go(next: string) {
    setPath(next)
    setSearch('')
  }

  function choose(directory: string) {
    onChange(directory)
    setOpen(false)
  }

  const folders = (tree.data ?? []).filter((e) => e.type === 'dir')
  const shown = folders.filter((e) => matchesText(search, e.path))

  return (
    <div className="space-y-2">
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={disabled}
        aria-expanded={open}
        onClick={() => {
          if (!open) go(value.replace(/\/+$/, ''))
          setOpen(!open)
        }}
      >
        <FolderGlassIcon className="size-5" aria-hidden="true" />
        {t('rootPicker.browse')}
      </Button>
      {open ? (
        <div
          role="group"
          aria-label={t('rootPicker.title')}
          className="space-y-2 rounded-lg border border-input p-2.5"
        >
          <div className="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              size="sm"
              variant="ghost"
              disabled={path === ''}
              onClick={() => go(parentOf(path))}
            >
              <ArrowUpGlassIcon className="size-5" aria-hidden="true" />
              {t('rootPicker.up')}
            </Button>
            <span className="min-w-0 flex-1 font-mono text-xs break-all">
              {path || t('values.repoRoot')}
            </span>
            <Button type="button" size="sm" onClick={() => choose(path)}>
              {t('rootPicker.use')}
            </Button>
          </div>
          {tree.isLoading ? (
            <p
              role="status"
              className="flex items-center gap-2 text-xs text-muted-foreground"
            >
              <LevelrailLoader size="row" decorative />
              {t('rootPicker.loading')}
            </p>
          ) : tree.error ? (
            <div role="alert" className="space-y-1.5 text-xs">
              <p className="text-destructive">{tree.error.message}</p>
              <p className="text-muted-foreground">
                {t('rootPicker.errorHint')}
              </p>
              <div className="flex flex-wrap gap-2">
                <Button
                  type="button"
                  size="sm"
                  variant="outline"
                  onClick={() => void tree.refetch()}
                >
                  {t('rootPicker.retry')}
                </Button>
                <Button
                  size="sm"
                  variant="outline"
                  render={<a href={gitSettingsPath('github')} />}
                  nativeButton={false}
                >
                  {t('rootPicker.settings')}
                </Button>
              </div>
            </div>
          ) : (
            <>
              <Input
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder={t('rootPicker.search')}
                aria-label={t('rootPicker.search')}
                className="h-8 text-sm"
              />
              {shown.length === 0 ? (
                <p className="text-xs text-muted-foreground">
                  {t('rootPicker.empty')}
                </p>
              ) : (
                <ul className="max-h-56 overflow-y-auto">
                  {shown.map((e) => (
                    <li key={e.path}>
                      <button
                        type="button"
                        onClick={() => go(e.path)}
                        className="flex w-full items-center gap-2 rounded-md px-2 py-1 text-left font-mono text-sm hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
                      >
                        <FolderGlassIcon
                          className="size-5 shrink-0 text-muted-foreground"
                          aria-hidden="true"
                        />
                        <span className="min-w-0 flex-1 break-all">
                          {e.path.split('/').pop()}
                        </span>
                        <ChevronRightGlassIcon
                          className="size-5 shrink-0 text-muted-foreground"
                          aria-hidden="true"
                        />
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </>
          )}
        </div>
      ) : null}
    </div>
  )
}

// ref: a0eb29a21643
