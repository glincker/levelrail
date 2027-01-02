import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useNavigate } from '@tanstack/react-router'
import {
  BoxGlassIcon,
  ComputerGlassIcon,
  GlobeGlassIcon,
  LayersGlassIcon,
  PackageGlassIcon,
  TerminalGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { LiftCheck } from '@/components/ui/lift-check'
import type { MoreWay } from '../../lib/newAppView'
import { ImportFrontDoor } from '../ImportFrontDoor'
import { SitePublisher } from '../dropdeploy/SitePublisher'
import type { ImportPlan, ImportPlanRequest } from '../../queries/imports'
import { DeployFromComputer } from './DeployFromComputer'
import { ImageFileDrop } from './ImageFileDrop'
import { K8sYamlImport } from './K8sYamlImport'
import { K8sClusterImport } from './K8sClusterImport'
import { SectionHeading } from './SectionHeading'
import { useReleaseNewAppGuard } from '../../hooks/useNewAppGuard'

type WayKey = Exclude<MoreWay, 'none'>

const WAYS: { key: WayKey; icon: UiIcon }[] = [
  { key: 'image', icon: BoxGlassIcon },
  { key: 'compose', icon: LayersGlassIcon },
  { key: 'run', icon: TerminalGlassIcon },
  { key: 'site', icon: GlobeGlassIcon },
  { key: 'computer', icon: ComputerGlassIcon },
  { key: 'k8s', icon: PackageGlassIcon },
  { key: 'file', icon: BoxGlassIcon },
]

/**
 * One row of non-git starts. Picking a card opens its form inline below the
 * row; only one is open at a time.
 */
export function MoreWays({
  onPlan,
  embedded = false,
  defaultOpen = null,
  open: openProp,
  onOpenChange,
}: {
  onPlan: (plan: ImportPlan, request: ImportPlanRequest) => void
  /** Drop the card chrome when the parent already frames it. */
  embedded?: boolean
  /** Form to show on first render, so a parent tile needs no second click. */
  defaultOpen?: WayKey | null
  /** Controlled form, e.g. from the URL; undefined falls back to defaultOpen. */
  open?: MoreWay
  onOpenChange?: (way: MoreWay) => void
}) {
  const { t } = useTranslation(['newApp', 'imageFile'])
  const navigate = useNavigate()
  const releaseGuard = useReleaseNewAppGuard()
  const [localOpen, setLocalOpen] = useState<WayKey | null>(defaultOpen)
  const open: WayKey | null = onOpenChange
    ? openProp === 'none'
      ? null
      : (openProp ?? defaultOpen)
    : localOpen
  const setOpen = (way: WayKey | null) => {
    if (onOpenChange) onOpenChange(way ?? 'none')
    else setLocalOpen(way)
  }
  const openBuildLog = (appName: string, result: { deployId: string }) => {
    toast.add({
      title: t('toast.created', { name: appName }),
      description: t('toast.watching'),
      type: 'success',
    })
    if (result.deployId) {
      releaseGuard()
      void navigate({
        to: '/apps/$name/deploys/$deployId/logs',
        params: { name: appName, deployId: result.deployId },
      })
    }
  }

  return (
    <section
      aria-labelledby="new-app-more"
      className={cn(
        'space-y-3',
        !embedded && 'rounded-xl border border-border bg-card p-3 shadow-xs',
      )}
    >
      <div className={embedded ? 'sr-only' : undefined}>
        <SectionHeading id="new-app-more">{t('more.title')}</SectionHeading>
      </div>
      <ul className="grid grid-cols-[repeat(auto-fill,minmax(min(15rem,100%),1fr))] gap-2">
        {WAYS.map(({ key, icon: WayIcon }) => (
          <li key={key}>
            <button
              type="button"
              aria-expanded={open === key}
              aria-controls="new-app-more-panel"
              onClick={() => {
                setOpen(open === key ? null : key)
              }}
              data-selected={open === key}
              className="glinr-lift flex h-full w-full items-start gap-2.5 p-2.5 pr-9 text-left outline-none"
            >
              <WayIcon
                className={cn(
                  'mt-0.5 size-6 shrink-0',
                  open === key ? 'text-tone-accent' : 'text-muted-foreground',
                )}
                aria-hidden="true"
              />
              {open === key ? <LiftCheck className="top-2 right-2" /> : null}
              <span className="min-w-0 flex-1">
                <span className="block text-sm font-medium text-foreground">
                  {key === 'file'
                    ? t('imageFile:card.title')
                    : t(`more.${key}.title`)}
                </span>
                <span className="block text-xs text-muted-foreground">
                  {key === 'file'
                    ? t('imageFile:card.hint')
                    : t(`more.${key}.hint`)}
                </span>
              </span>
            </button>
          </li>
        ))}
      </ul>
      {open ? (
        <div
          id="new-app-more-panel"
          className="space-y-2 rounded-container border border-border bg-card p-3 shadow-card"
        >
          {open === 'site' ? (
            <SitePublisher onPublished={openBuildLog} />
          ) : open === 'computer' ? (
            <DeployFromComputer onPublished={openBuildLog} />
          ) : open === 'k8s' ? (
            <div className="grid gap-4">
              <K8sYamlImport />
              <K8sClusterImport />
            </div>
          ) : open === 'file' ? (
            <ImageFileDrop />
          ) : (
            <ImportFrontDoor onPlan={onPlan} />
          )}
          <Button
            type="button"
            size="sm"
            variant="ghost"
            onClick={() => {
              setOpen(null)
            }}
          >
            {t('more.hide')}
          </Button>
        </div>
      ) : null}
    </section>
  )
}
