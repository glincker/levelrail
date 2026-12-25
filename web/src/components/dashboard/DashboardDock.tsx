import { Suspense, lazy } from 'react'
import { useTranslation } from 'react-i18next'
import {
  EllipsisGlassIcon,
  EyeGlassIcon,
  EyeOffGlassIcon,
  RocketGlassIcon,
  SlidersHorizontalGlassIcon,
} from '@thesvg/ui-react'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import '../../styles/dockMotion.css'
import { useDashboardLayout } from '../../hooks/useDashboardLayout'
import { useIsRoot } from '../../hooks/useIsRoot'
import {
  useMeQuickstart,
  useQuickstartRestore,
} from '../../queries/meQuickstart'
import { ModeCard } from '../mode/ModeCard'
import { NewAppMenu } from '../NewAppMenu'
import { DOCK_ROUND } from './DockBubble'
import { DockTip } from './DockTip'

const QuickstartBubble = lazy(() => import('./QuickstartBubble'))
const DashboardNotices = lazy(() =>
  import('../notices/DashboardNotices').then((m) => ({
    default: m.DashboardNotices,
  })),
)

function DockMenu({ onCustomize }: { onCustomize?: () => void }) {
  const { t } = useTranslation(['dashboard', 'getStarted'])
  const isRoot = useIsRoot()
  const guide = useMeQuickstart().data
  const { canRestore, restore, pending } = useQuickstartRestore({
    done: t('getStarted:quickstart.shownAgain'),
    failed: t('getStarted:quickstart.showAgainFailed'),
  })
  // Bringing back a finished checklist would show nothing.
  const canShow =
    isRoot &&
    canRestore &&
    guide?.steps.some((s) => !s.optional && !s.done) === true
  const { heroHidden, hideHero } = useDashboardLayout()
  // The track belongs to the header, so it has no switch of its own while that is hidden.
  const parts = heroHidden('hero')
    ? (['hero'] as const)
    : (['track', 'hero'] as const)
  return (
    <DropdownMenu>
      <DockTip label={t('dock.more')}>
        <DropdownMenuTrigger aria-label={t('dock.more')} className={DOCK_ROUND}>
          <EllipsisGlassIcon aria-hidden="true" />
        </DropdownMenuTrigger>
      </DockTip>
      <DropdownMenuContent align="end" className="w-64">
        {onCustomize ? (
          <DropdownMenuItem onClick={onCustomize}>
            <SlidersHorizontalGlassIcon size="1.4em" aria-hidden="true" />
            {t('customize.edit')}
          </DropdownMenuItem>
        ) : null}
        {parts.map((part) => {
          const hidden = heroHidden(part)
          const Icon = hidden ? EyeGlassIcon : EyeOffGlassIcon
          return (
            <DropdownMenuItem
              key={part}
              // Phones never draw the track.
              onClick={() => {
                hideHero(part, !hidden)
              }}
            >
              <Icon size="1.4em" aria-hidden="true" />
              {t(
                `dock.${hidden ? 'show' : 'hide'}${part === 'track' ? 'Track' : 'Hero'}`,
              )}
            </DropdownMenuItem>
          )
        })}
        {canShow ? (
          <DropdownMenuItem disabled={pending} onClick={restore}>
            <RocketGlassIcon size="1.4em" aria-hidden="true" />
            {t('dock.showGuide')}
          </DropdownMenuItem>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/** The hero's action dock: start something new, then everything waiting as small bubbles. */
export function DashboardDock({
  onCustomize,
  setupInPage = false,
}: {
  onCustomize?: () => void
  /** The page already shows the mode and checklist cards, so their bubbles stay out. */
  setupInPage?: boolean
}) {
  const { t } = useTranslation('dashboard')
  const isRoot = useIsRoot()
  return (
    <div
      role="group"
      aria-label={t('dock.label')}
      className="action-dock flex max-w-full flex-wrap items-center gap-1 rounded-2xl bg-card/70 p-1.5 shadow-sm ring-1 ring-border/60 max-sm:w-full"
    >
      <NewAppMenu quickStarts />
      <span
        aria-hidden="true"
        className="mx-1 h-6 w-px bg-border max-sm:hidden"
      />
      <span className="flex items-center empty:hidden max-sm:ml-auto">
        <Suspense fallback={null}>
          <DashboardNotices bubble warningsOnly={setupInPage} />
          {isRoot && !setupInPage ? <QuickstartBubble /> : null}
        </Suspense>
        {setupInPage ? null : <ModeCard bubble />}
        <DockMenu onCustomize={onCustomize} />
      </span>
    </div>
  )
}

// ref: 09b7dd69b965
