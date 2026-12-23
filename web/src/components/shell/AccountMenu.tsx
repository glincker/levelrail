import { lazy, Suspense, useState, type ReactElement } from 'react'
import { Link, useRouterState } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  BookOpenGlassIcon,
  SettingsGlassIcon,
  SlidersHorizontalGlassIcon,
} from '@thesvg/ui-react'
import { SidebarMenuButton, useSidebar } from '@/components/ui/sidebar'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { cn } from '@/lib/utils'
import { useAuthUsername } from '../../hooks/useAuthUsername'
import { useBrand } from '../../hooks/useBrand'
import { sessionQueryOptions } from '../../queries/security'
import { useLogout } from '../../queries/auth'
import { UserAvatar } from '../UserAvatar'
import { SELF_AVATAR_URL } from '../../lib/avatarMisses'
import {
  useSelfAvatarStyle,
  useSelfAvatarVersion,
} from '../../queries/accountAvatar'
import { teamListQueryOptions } from '../../queries/teams'
import { ClipReveal } from '@/components/ui/ClipReveal'

// The dialog chunk loads on first open so it never weighs on the first paint.
const SidebarCustomizeDialog = lazy(() =>
  import('./SidebarCustomizeDialog').then((m) => ({
    default: m.SidebarCustomizeDialog,
  })),
)

const AccountMenuBody = lazy(() => import('./AccountMenuBody'))

const FOOTER_BUTTON =
  'inline-flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-md text-sidebar-foreground/70 outline-hidden transition-colors duration-150 hover:bg-state-accent/10 hover:text-sidebar-foreground focus-visible:ring-2 focus-visible:ring-sidebar-ring motion-reduce:transition-none pointer-coarse:size-9 [&_svg]:size-4 [&_svg]:shrink-0'

function FooterTip({
  label,
  side,
  children,
}: {
  label: string
  side: 'top' | 'right'
  children: ReactElement
}) {
  return (
    <Tooltip>
      <TooltipTrigger render={children} />
      <TooltipContent side={side}>{label}</TooltipContent>
    </Tooltip>
  )
}

/** AccountMenu is the sidebar footer: avatar and name opening the account, theme, help and sign-out menu. */
export function AccountMenu({
  showCustomize = true,
}: {
  showCustomize?: boolean
}) {
  const { t } = useTranslation()
  const { t: tTeams } = useTranslation('teams')
  const { state, isMobile } = useSidebar()
  const [customizeOpen, setCustomizeOpen] = useState(false)
  const settingsActive = useRouterState({
    select: (r) => r.location.pathname.startsWith('/settings'),
  })
  const brand = useBrand()
  const username = useAuthUsername()
  const logout = useLogout()
  const session = useQuery(sessionQueryOptions()).data
  const avatarVersion = useSelfAvatarVersion()
  const [avatarStyle] = useSelfAvatarStyle(username ?? '')
  const teams = useQuery(teamListQueryOptions()).data
  const role = teams?.length === 1 ? teams[0]?.role : undefined
  const name = session?.display_name || username || '?'
  const email = session?.username.includes('@') ? session.username : undefined
  const avatar = (
    <UserAvatar
      src={session?.has_avatar === false ? '' : SELF_AVATAR_URL}
      version={avatarVersion}
      avatarStyle={avatarStyle ?? undefined}
      name={name}
      size="sm"
    />
  )
  const subline = role ? tTeams(`roles.${role}`) : email
  const tipSide = state === 'collapsed' && !isMobile ? 'right' : 'top'
  return (
    <div className="flex items-center gap-1 group-data-[collapsible=icon]:flex-col">
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <SidebarMenuButton
              size="lg"
              tooltip={[name, subline].filter(Boolean).join(' · ')}
              className="h-11 min-w-0 flex-1 gap-2 !p-2 group-data-[collapsible=icon]:flex-none group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:!p-1.5"
            />
          }
        >
          {avatar}
          <span className="flex min-w-0 flex-1 flex-col items-start text-left group-data-[collapsible=icon]:hidden">
            <span className="max-w-full truncate text-sm leading-4 font-medium">
              <ClipReveal text={name} />
              {name}
            </span>
            {subline ? (
              <span
                title={role ? tTeams(`roles.${role}Hint`) : subline}
                className="max-w-full truncate text-xs leading-4 text-sidebar-foreground/60"
              >
                {subline}
              </span>
            ) : null}
          </span>
        </DropdownMenuTrigger>
        <DropdownMenuContent
          side={state === 'collapsed' ? 'right' : 'top'}
          align="end"
          className="w-72 p-0"
        >
          <Suspense fallback={<div className="h-48" />}>
            <AccountMenuBody
              avatar={avatar}
              name={name}
              email={email}
              role={role || undefined}
              collapsed={state === 'collapsed'}
              showCustomize={showCustomize}
              onCustomize={() => {
                setCustomizeOpen(true)
              }}
              discussionsUrl={brand.DiscussionsURL || undefined}
              docsUrl={brand.DocsURL || undefined}
              signingOut={logout.isPending}
              onSignOut={() => {
                logout.mutate()
              }}
            />
          </Suspense>
        </DropdownMenuContent>
      </DropdownMenu>
      <div className="flex shrink-0 items-center gap-0.5 group-data-[collapsible=icon]:flex-col">
        <FooterTip side={tipSide} label={t('shell.accountMenu.settings')}>
          <Link
            to="/settings"
            aria-label={t('shell.accountMenu.settings')}
            aria-current={settingsActive ? 'page' : undefined}
            className={cn(
              FOOTER_BUTTON,
              settingsActive && 'bg-state-accent/10 text-sidebar-foreground',
            )}
          >
            <SettingsGlassIcon aria-hidden="true" />
          </Link>
        </FooterTip>
        <FooterTip side={tipSide} label={t('shell.accountMenu.help')}>
          <Link
            to="/help"
            aria-label={t('shell.accountMenu.help')}
            className={FOOTER_BUTTON}
          >
            <BookOpenGlassIcon aria-hidden="true" />
          </Link>
        </FooterTip>
        {showCustomize ? (
          <FooterTip side={tipSide} label={t('shell.accountMenu.customize')}>
            <button
              type="button"
              aria-haspopup="dialog"
              aria-label={t('shell.accountMenu.customize')}
              onClick={() => {
                setCustomizeOpen(true)
              }}
              className={FOOTER_BUTTON}
            >
              <SlidersHorizontalGlassIcon aria-hidden="true" />
            </button>
          </FooterTip>
        ) : null}
      </div>
      {customizeOpen ? (
        <Suspense fallback={null}>
          <SidebarCustomizeDialog
            open={customizeOpen}
            onOpenChange={setCustomizeOpen}
          />
        </Suspense>
      ) : null}
    </div>
  )
}
