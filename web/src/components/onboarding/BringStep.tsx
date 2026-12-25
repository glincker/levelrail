import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ArrowRightGlassIcon,
  ContainerGlassIcon,
  FolderGlassIcon,
  LayersGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { useAdoptDiscovery } from '../../queries/adoptDiscovery'
import { BrandIcon } from '../BrandIcon'
import { BrandTile } from '../BrandLogoBadge'
import { AdoptFolders } from '../migrate/AdoptFolders'
import { HostContainers } from '../migrate/AdoptPanel'
import { SOURCE_MARKS, type MigrateSource } from '../../lib/migrateSources'
import { LogoTiles } from './LogoTiles'
import { MiniWizard } from './MiniWizard'

const SOURCES: readonly { id: MigrateSource; name: string }[] = [
  { id: 'coolify', name: 'Coolify' },
  { id: 'dokploy', name: 'Dokploy' },
  { id: 'caprover', name: 'CapRover' },
  { id: 'dokku', name: 'Dokku' },
  { id: 'compose', name: 'Docker Compose' },
  { id: 'portainer', name: 'Portainer' },
  { id: 'heroku', name: 'Heroku' },
  { id: 'vercel', name: 'Vercel' },
]

type Place = 'platform' | 'containers' | 'folder'
const PLACES: readonly { id: Place; Icon: UiIcon }[] = [
  { id: 'platform', Icon: LayersGlassIcon },
  { id: 'containers', Icon: ContainerGlassIcon },
  { id: 'folder', Icon: FolderGlassIcon },
]

/** BringStep asks where things run today, then opens only the import that fits. */
export default function BringStep() {
  const { t } = useTranslation('onboarding')
  const [place, setPlace] = useState<Place | null>(null)
  const found = useAdoptDiscovery().data?.candidates.length ?? 0
  return (
    <MiniWizard
      title={t(place ? `bring.${place}.title` : 'bring.where')}
      index={place ? 1 : 0}
      count={2}
      onBack={place ? () => setPlace(null) : undefined}
    >
      {place === null ? (
        <ul className="grid gap-3 sm:grid-cols-3">
          {PLACES.map(({ id, Icon }) => (
            <li key={id}>
              <button
                type="button"
                onClick={() => setPlace(id)}
                className="glinr-lift flex size-full flex-col items-start gap-3 p-4 text-left outline-none"
              >
                <span className="flex w-full items-center justify-between gap-2">
                  <Icon aria-hidden="true" className="size-8 text-brand" />
                  {id === 'containers' && found > 0 ? (
                    <Badge variant="accent">
                      {t('bring.found', { n: found })}
                    </Badge>
                  ) : (
                    <ArrowRightGlassIcon
                      aria-hidden="true"
                      className="size-5 text-muted-foreground"
                    />
                  )}
                </span>
                <span className="space-y-1">
                  <span className="block text-base font-semibold">
                    {t(`bring.${id}.label`)}
                  </span>
                  <span className="block text-sm text-muted-foreground">
                    {t(`bring.${id}.hint`)}
                  </span>
                </span>
                {id === 'platform' ? (
                  <span aria-hidden="true" className="flex gap-2">
                    {SOURCES.slice(0, 4).map((s) => (
                      <BrandIcon
                        key={s.id}
                        name={SOURCE_MARKS[s.id]}
                        className="size-6"
                      />
                    ))}
                  </span>
                ) : null}
              </button>
            </li>
          ))}
        </ul>
      ) : null}
      {place === 'platform' ? (
        <LogoTiles
          label={t('bring.platform.title')}
          tiles={SOURCES.map(({ id, name }) => ({
            id,
            name,
            mark: <BrandTile name={SOURCE_MARKS[id]} label={name} />,
          }))}
          link={(id, props) => (
            <Link
              to="/migrate"
              search={{ from: SOURCES.find((s) => s.id === id)?.id }}
              {...props}
            />
          )}
        />
      ) : null}
      {place === 'containers' ? <HostContainers /> : null}
      {place === 'folder' ? <AdoptFolders bare /> : null}
    </MiniWizard>
  )
}

// ref: 219409f4319e
