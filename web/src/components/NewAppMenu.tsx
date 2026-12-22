import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ChevronDownGlassIcon,
  DatabaseGlassIcon,
  GitBranchGlassIcon,
  LayersGlassIcon,
  PackageGlassIcon,
  PlusGlassIcon,
} from '@thesvg/ui-react'
import { BrandIcon } from './BrandIcon'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { cn } from '@/lib/utils'
import { CreateResourceWizard } from './CreateResourceWizard'
import { DockTip } from './dashboard/DockTip'

// No inner borders, so the two halves meet on one hairline.
const HALF = 'border-y-0 border-r-0 bg-clip-border focus-visible:z-10'
const QUICK_START =
  'h-10 gap-1.5 rounded-full px-3 hover:border-border hover:bg-foreground/8 active:bg-foreground/12 active:shadow-inner max-sm:hidden [&_svg]:transition-colors hover:[&_svg]:text-state-accent focus-visible:[&_svg]:text-state-accent'

type Quick =
  | { kind: 'start' }
  | {
      kind: 'option'
      value:
        | 'dockerfile-git'
        | 'docker-image'
        | 'docker-compose'
        | 'browse-templates'
    }
  | { kind: 'database' }

const QUICK_STARTS = ['git', 'template', 'compose'] as const

/** NewAppMenu is the New app button plus a caret that jumps straight to a deploy source, skipping the picker step. */
export function NewAppMenu({
  quickStarts = false,
}: {
  /** Also show the most used sources as buttons; phones keep them in the caret menu. */
  quickStarts?: boolean
}) {
  const { t } = useTranslation('dashboard')
  const [quick, setQuick] = useState<Quick | null>(null)
  const items = [
    {
      key: 'git',
      title: t('newApp.items.git.title'),
      hint: t('newApp.items.git.hint'),
      icon: <GitBranchGlassIcon size="1.4em" />,
      to: { kind: 'option', value: 'dockerfile-git' } as const,
    },
    {
      key: 'image',
      title: t('newApp.items.image.title'),
      hint: t('newApp.items.image.hint'),
      icon: <BrandIcon name="docker" className="size-4" />,
      to: { kind: 'option', value: 'docker-image' } as const,
    },
    {
      key: 'template',
      title: t('newApp.items.template.title'),
      hint: t('newApp.items.template.hint'),
      icon: <PackageGlassIcon size="1.4em" />,
      to: { kind: 'option', value: 'browse-templates' } as const,
    },
    {
      key: 'compose',
      title: t('newApp.items.compose.title'),
      hint: t('newApp.items.compose.hint'),
      icon: <LayersGlassIcon size="1.4em" />,
      to: { kind: 'option', value: 'docker-compose' } as const,
    },
    {
      key: 'database',
      title: t('newApp.items.database.title'),
      hint: t('newApp.items.database.hint'),
      icon: <DatabaseGlassIcon size="1.4em" />,
      to: { kind: 'database' } as const,
    },
  ]
  return (
    <>
      <span className="inline-flex">
        <DockTip label={t('newApp.label')}>
          <Button
            size="sm"
            aria-haspopup="dialog"
            className={cn(
              HALF,
              'rounded-r-none!',
              quickStarts && 'h-10 pl-3.5 max-sm:h-10',
            )}
            onClick={() => {
              setQuick({ kind: 'start' })
            }}
          >
            <PlusGlassIcon size="1.4em" />
            {t('newApp.label')}
          </Button>
        </DockTip>
        <DropdownMenu>
          <DockTip label={t('newApp.more')}>
            <DropdownMenuTrigger
              render={
                <Button
                  size="sm"
                  aria-label={t('newApp.more')}
                  className={cn(
                    HALF,
                    'rounded-l-none! border-l-(--glinr-accent-ink)/35 px-2.5 aria-expanded:bg-(--glinr-accent-solid-active) motion-safe:[&_svg]:transition-transform aria-expanded:[&_svg]:rotate-180',
                    quickStarts && 'h-10 max-sm:h-10',
                  )}
                />
              }
            >
              <ChevronDownGlassIcon size="1.4em" />
            </DropdownMenuTrigger>
          </DockTip>
          <DropdownMenuContent className="w-60">
            {items.map((i) => (
              <DropdownMenuItem
                key={i.key}
                onClick={() => {
                  setQuick(i.to)
                }}
              >
                {i.icon}
                <span className="flex flex-col">
                  <span className="text-foreground">{i.title}</span>
                  <span className="text-xs text-muted-foreground">
                    {i.hint}
                  </span>
                </span>
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      </span>
      {quickStarts
        ? QUICK_STARTS.map((key) => {
            const item = items.find((i) => i.key === key)
            if (!item) return null
            return (
              <DockTip key={key} label={item.title}>
                <Button
                  size="sm"
                  variant="ghost"
                  aria-haspopup="dialog"
                  data-motion={key}
                  className={QUICK_START}
                  onClick={() => {
                    setQuick(item.to)
                  }}
                >
                  {item.icon}
                  {t(`dock.${key}`)}
                </Button>
              </DockTip>
            )
          })
        : null}
      {quick ? (
        <CreateResourceWizard
          key={JSON.stringify(quick)}
          open
          onOpenChange={(o) => {
            if (!o) setQuick(null)
          }}
          scope={quick.kind === 'database' ? 'databases' : undefined}
          initialSelected={quick.kind === 'option' ? quick.value : undefined}
        />
      ) : null}
    </>
  )
}
