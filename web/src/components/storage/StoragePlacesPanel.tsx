import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ServerGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { RoleGate } from '@/components/ui/RoleGate'
import { StoragePresetTile } from '../BackupProviderTile'
import { CreateStorageDestinationDialog } from '../CreateStorageDestinationDialog'
import { TestButton } from '../StorageDestinationTable'
import { useStorageDestinationsOptional } from '../../queries/storage'
import { formatSize } from '../../lib/format'
import { STORAGE_PRESET_LABEL } from '../../lib/storageProviders'
import { ClipReveal } from '@/components/ui/ClipReveal'

const SHOWN = 4

export default function StoragePlacesPanel() {
  const { t } = useTranslation('storage')
  const destinations = useStorageDestinationsOptional()
  const [adding, setAdding] = useState(false)
  const list = destinations.data ?? []

  return (
    <section
      aria-labelledby="storage-places-title"
      className="flex flex-col gap-2 rounded-lg border border-border px-4 py-3"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 id="storage-places-title" className="text-sm font-medium">
          {t('places.title')}
        </h2>
        <div className="flex items-center gap-2">
          <Button
            variant="ghost"
            size="sm"
            render={<Link to="/settings/storage" />}
          >
            {t('places.manage')}
          </Button>
          <RoleGate ability="write:sensitive">
            <Button
              size="sm"
              disabled={!destinations.data}
              onClick={() => {
                setAdding(true)
              }}
            >
              {t('places.add')}
            </Button>
          </RoleGate>
        </div>
      </div>
      {destinations.isError ? (
        <p className="text-sm text-muted-foreground">
          {destinations.error.message}
        </p>
      ) : destinations.data && list.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('places.empty')}</p>
      ) : (
        <ul className="divide-y divide-border">
          {list.slice(0, SHOWN).map((d) => (
            <li key={d.id} className="flex items-center gap-2 py-1.5">
              {d.preset === 'agent' ? (
                <ServerGlassIcon className="size-5" aria-hidden="true" />
              ) : (
                <StoragePresetTile
                  preset={d.preset}
                  label={STORAGE_PRESET_LABEL[d.preset]}
                />
              )}
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm font-medium">
                  <ClipReveal text={d.name} />
                  {d.name}
                </p>
                <p className="truncate text-xs text-muted-foreground">
                  <ClipReveal
                    text={d.kind === 'agent' ? d.directory : d.bucket}
                  />
                  {d.kind === 'agent' ? d.directory : d.bucket}
                  {d.used_bytes > 0 ? ` · ${formatSize(d.used_bytes)}` : ''}
                </p>
              </div>
              {d.over_quota ? (
                <Badge variant="destructive">{t('places.overQuota')}</Badge>
              ) : null}
              <RoleGate ability="write:sensitive">
                <TestButton dest={d} />
              </RoleGate>
            </li>
          ))}
        </ul>
      )}
      {list.length > SHOWN ? (
        <Link
          to="/settings/storage"
          className="text-xs text-muted-foreground hover:text-foreground"
        >
          {t('places.more', { count: list.length - SHOWN })}
        </Link>
      ) : null}
      {adding ? (
        <CreateStorageDestinationDialog open onOpenChange={setAdding} />
      ) : null}
    </section>
  )
}

// ref: 359b8aab5342
