import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { CopyGlassIcon, FolderGlassIcon, TagGlassIcon } from '@thesvg/ui-react'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { copyText } from '@/lib/clipboard'
import { ListSkeleton } from '@/components/ui/list-skeleton'
import { ModalShell } from '@/components/ui/modal-shell'
import { Button } from '@/components/ui/button'
import {
  useRegistryCredentialRepositories,
  useRegistryCredentialTags,
} from '../queries/registryCredentials'
import type { RegistryCredential } from '../types/registryCredential'

// Browses a stored external registry credential's own catalog: pick a
// repository, then see its tags, the same two-level drill-down
// RegistryImagePicker.tsx uses for the built-in registry's own catalog.
// A tag can be copied, or carried into the new app form to deploy it.
export function BrowseRegistryCredentialDialog({
  credential,
}: {
  credential: RegistryCredential
}) {
  const [open, setOpen] = useState(false)
  const [selectedRepo, setSelectedRepo] = useState<string | null>(null)
  const [filter, setFilter] = useState('')
  const { t } = useTranslation('registryCredentials')
  const { t: tc } = useTranslation('buildCenter')

  const repos = useRegistryCredentialRepositories(credential.id, open)
  const tags = useRegistryCredentialTags(credential.id, selectedRepo, open)

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      setSelectedRepo(null)
      setFilter('')
    }
  }

  const needle = filter.trim().toLowerCase()
  const shownRepos = (repos.data ?? []).filter((r) =>
    r.toLowerCase().includes(needle),
  )

  function copyRef(tag: string, prefix = '') {
    const ref = `${prefix}${credential.registry_host}/${selectedRepo ?? ''}:${tag}`
    void copyText(ref).then((ok) => {
      toast.add(
        ok
          ? { title: t('browse.copied', { ref }), type: 'success' }
          : { title: t('browse.copyFailed'), type: 'error' },
      )
    })
  }

  return (
    <>
      <Button
        variant="outline"
        size="sm"
        onClick={() => {
          handleOpenChange(true)
        }}
      >
        <FolderGlassIcon className="size-5" aria-hidden="true" />
        {t('browse.open')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="md"
        title={t('browse.title', { name: credential.name })}
        subtitle={t('browse.subtitle', { host: credential.registry_host })}
        focusBody
      >
        <div className="grid gap-4">
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-4">
            <div className="space-y-1.5">
              <p className="text-xs font-medium text-muted-foreground">
                {t('browse.repositories')}
              </p>
              <Input
                type="search"
                value={filter}
                aria-label={t('browse.filter')}
                placeholder={t('browse.filter')}
                onChange={(e) => {
                  setFilter(e.target.value)
                }}
              />
              {repos.isLoading ? (
                <ListSkeleton rows={3} />
              ) : repos.isError ? (
                <p role="alert" className="text-sm text-destructive">
                  {repos.error.message}
                </p>
              ) : shownRepos.length === 0 ? (
                <p className="text-sm text-muted-foreground">
                  {t('browse.noRepositories')}
                </p>
              ) : (
                <ul className="max-h-64 space-y-0.5 overflow-y-auto">
                  {shownRepos.map((repo) => (
                    <li key={repo}>
                      <button
                        type="button"
                        onClick={() => setSelectedRepo(repo)}
                        className={`w-full truncate rounded px-2 py-1 text-left font-mono text-sm hover:bg-muted ${
                          selectedRepo === repo
                            ? 'bg-muted text-foreground'
                            : 'text-muted-foreground'
                        }`}
                      >
                        {repo}
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </div>

            <div className="space-y-1.5">
              <p className="text-xs font-medium text-muted-foreground">
                {t('browse.tags')}
              </p>
              {!selectedRepo ? (
                <p className="text-sm text-muted-foreground">
                  {t('browse.selectRepository')}
                </p>
              ) : tags.isLoading ? (
                <ListSkeleton rows={3} />
              ) : tags.isError ? (
                <p role="alert" className="text-sm text-destructive">
                  {tags.error.message}
                </p>
              ) : (tags.data ?? []).length === 0 ? (
                <p className="text-sm text-muted-foreground">
                  {t('browse.noTags')}
                </p>
              ) : (
                <ul className="max-h-64 space-y-0.5 overflow-y-auto">
                  {(tags.data ?? []).map((tag) => (
                    <li
                      key={tag}
                      className="flex items-center gap-1.5 rounded px-2 py-1 font-mono text-sm text-muted-foreground"
                    >
                      <TagGlassIcon
                        className="size-4.5 shrink-0"
                        aria-hidden="true"
                      />
                      <span className="min-w-0 flex-1 truncate" title={tag}>
                        {tag}
                      </span>
                      <Button
                        variant="outline"
                        size="sm"
                        nativeButton={false}
                        aria-label={tc('registryContents.deployLabel', { tag })}
                        render={
                          <Link
                            to="/apps/new"
                            search={{
                              deploy: '1',
                              image: `${credential.registry_host}/${selectedRepo}:${tag}`,
                            }}
                          />
                        }
                      >
                        {tc('registryContents.deploy')}
                      </Button>
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        aria-label={t('browse.copyPull', { tag })}
                        title={t('browse.copyPull', { tag })}
                        onClick={() => {
                          copyRef(tag, 'docker pull ')
                        }}
                      >
                        docker pull
                      </Button>
                      <Button
                        type="button"
                        variant="ghost"
                        size="icon-sm"
                        aria-label={t('browse.copy', { tag })}
                        title={t('browse.copy', { tag })}
                        onClick={() => {
                          copyRef(tag)
                        }}
                      >
                        <CopyGlassIcon
                          className="size-4.5"
                          aria-hidden="true"
                        />
                      </Button>
                    </li>
                  ))}
                </ul>
              )}
            </div>
          </div>
        </div>
      </ModalShell>
    </>
  )
}
