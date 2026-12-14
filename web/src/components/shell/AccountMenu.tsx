import { lazy, Suspense, useState, type ReactElement } from 'react'
import { Link, useRouterState } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  BookOpenGlassIcon,
  ChevronRightGlassIcon,
  LogOutGlassIcon,
  MessageCircleGlassIcon,
  MonitorGlassIcon,
  MoonGlassIcon,
  SettingsGlassIcon,
  SlidersHorizontalGlassIcon,
  SquarePenGlassIcon,
  SunGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import { CircleQuestionMarkGlassIcon } from '@thesvg/ui-react'
import { SidebarMenuButton, useSidebar } from '@/components/ui/sidebar'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLinkItem,
  DropdownMenuSeparator,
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
import { TeamRoleBadge } from '../teams/TeamRoleBadge'
import { useTheme, type Theme } from '../ThemeProvider'
import { useAttentionSummary } from './useAttentionSummary'

// The dialog chunk loads on first open so it never weighs on the first paint.
const SidebarCustomizeDialog = lazy(() =>
  import('./SidebarCustomizeDialog').then((m) => ({
    default: m.SidebarCustomizeDialog,
  })),
)

const FOOTER_BUTTON =
  'inline-flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-md text-sidebar-foreground/70 outline-hidden transition-colors duration-150 hover:bg-state-accent/10 hover:text-sidebar-foreground focus-visible:ring-2 focus-visible:ring-sidebar-ring motion-reduce:transition-none pointer-coarse:size-9 [&_svg]:size-4 [&_svg]:shrink-0'

function FooterTip({
  label,
  children,
}: {
  label: string
  children: ReactElement
}) {
  return (
    <Tooltip>
      <TooltipTrigger render={children} />
      <TooltipContent side="top">{label}</TooltipContent>
    </Tooltip>
  )
}

const THEMES: { value: Theme; icon: UiIcon }[] = [
  { value: 'system', icon: MonitorGlassIcon },
  { value: 'light', icon: SunGlassIcon },
  { value: 'dark', icon: MoonGlassIcon },
]

function ThemeRow() {
  const { t } = useTranslation()
  const { theme, setTheme } = useTheme()
  return (
    <div className="flex items-center justify-between gap-3 px-2 py-1.5 text-sm">
      <span>{t('shell.accountMenu.theme')}</span>
      <span
        role="radiogroup"
        aria-label={t('shell.accountMenu.theme')}
        className="flex rounded-full bg-foreground/[0.06] p-0.5 ring-1 ring-foreground/10 ring-inset"
      >
        {THEMES.map(({ value, icon: ThemeIcon }) => (
          <button
            key={value}
            type="button"
            role="radio"
            aria-checked={theme === value}
            aria-label={t(`shell.theme.${value}`)}
            onClick={() => {
              setTheme(value)
            }}
            className={cn(
              'rounded-full p-1.5 text-muted-foreground transition-colors hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring motion-reduce:transition-none',
              theme === value && 'bg-foreground/15 text-foreground',
            )}
          >
            <ThemeIcon className="size-3.5" />
          </button>
        ))}
      </span>
    </div>
  )
}

function StatusRow() {
  const { t } = useTranslation()
  const { level, count } = useAttentionSummary()
  const ok = level === 'ok'
  return (
    <DropdownMenuLinkItem
      render={<Link to="/status" />}
      className={cn(
        'justify-between gap-2 rounded-full px-3 py-1.5 text-xs',
        ok ? 'bg-foreground/[0.04]' : 'bg-tone-danger/10',
      )}
    >
      <span
        aria-hidden="true"
        className={cn(
          'size-2 shrink-0 rounded-full',
          ok ? 'bg-tone-info-solid' : 'bg-tone-danger-solid',
        )}
      />
      <span
        className={cn(
          'min-w-0 flex-1 truncate',
          ok ? 'text-muted-foreground' : 'text-tone-danger',
        )}
      >
        {ok
          ? t('shell.accountMenu.allNormal')
          : t('shell.accountMenu.issues', { count })}
      </span>
      <ChevronRightGlassIcon aria-hidden="true" className="!size-4" />
    </DropdownMenuLinkItem>
  )
}

/** AccountMenu is the sidebar footer: avatar and name opening the account, theme, help and sign-out menu. */
export function AccountMenu({
  showCustomize = true,
}: {
  showCustomize?: boolean
}) {
  const { t } = useTranslation()
  const { state } = useSidebar()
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
  const subline = role ? (
    <TeamRoleBadge role={role} />
  ) : email ? (
    <span className="truncate text-xs text-sidebar-foreground/60">{email}</span>
  ) : null
  return (
    <div className="flex items-center gap-0.5">
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <SidebarMenuButton
              size="lg"
              tooltip={name}
              className="h-9 min-w-0 flex-1 gap-2 !p-1.5"
            />
          }
        >
          {avatar}
          <span className="flex min-w-0 flex-col items-start text-left group-data-[collapsible=icon]:hidden">
            <span className="truncate text-sm font-medium">{name}</span>
            {subline}
          </span>
        </DropdownMenuTrigger>
        <DropdownMenuContent
          side={state === 'collapsed' ? 'right' : 'top'}
          align="end"
          className="w-72 p-0"
        >
          <div className="flex items-center gap-3 border-b border-foreground/10 px-3 py-3">
            {avatar}
            <span className="flex min-w-0 flex-1 flex-col">
              <span className="flex min-w-0 items-center gap-2">
                <span className="truncate text-sm font-semibold">{name}</span>
                {role ? <TeamRoleBadge role={role} /> : null}
              </span>
              {email ? (
                <span className="truncate text-xs text-muted-foreground">
                  {email}
                </span>
              ) : null}
            </span>
            <Link
              to="/settings/account"
              aria-label={t('shell.accountMenu.account')}
              className="inline-flex size-10 items-center justify-center rounded-md text-muted-foreground hover:bg-foreground/[0.06] hover:text-foreground"
            >
              <SettingsGlassIcon className="size-5" />
            </Link>
          </div>
          <div className="p-1">
            {state === 'collapsed' ? (
              <>
                <DropdownMenuLinkItem render={<Link to="/settings" />}>
                  <SettingsGlassIcon size="1.4em" />
                  {t('shell.accountMenu.settings')}
                </DropdownMenuLinkItem>
                {showCustomize ? (
                  <DropdownMenuItem
                    onClick={() => {
                      setCustomizeOpen(true)
                    }}
                  >
                    <SlidersHorizontalGlassIcon size="1.4em" />
                    {t('shell.accountMenu.customize')}
                  </DropdownMenuItem>
                ) : null}
              </>
            ) : null}
            {brand.DiscussionsURL ? (
              <DropdownMenuLinkItem
                render={
                  <a
                    href={brand.DiscussionsURL}
                    target="_blank"
                    rel="noreferrer"
                  />
                }
              >
                <MessageCircleGlassIcon size="1.4em" />
                {t('shell.accountMenu.feedback')}
              </DropdownMenuLinkItem>
            ) : null}
            <ThemeRow />
            <DropdownMenuLinkItem render={<Link to="/settings/updates" />}>
              <SquarePenGlassIcon size="1.4em" />
              {t('shell.accountMenu.changelog')}
            </DropdownMenuLinkItem>
            <DropdownMenuLinkItem render={<Link to="/help" />}>
              <CircleQuestionMarkGlassIcon size="1.4em" />
              {t('shell.accountMenu.help')}
            </DropdownMenuLinkItem>
            {brand.DocsURL ? (
              <DropdownMenuLinkItem
                render={
                  <a href={brand.DocsURL} target="_blank" rel="noreferrer" />
                }
              >
                <BookOpenGlassIcon size="1.4em" />
                {t('shell.accountMenu.docs')}
              </DropdownMenuLinkItem>
            ) : null}
            <DropdownMenuSeparator />
            <DropdownMenuItem
              disabled={logout.isPending}
              onClick={() => {
                logout.mutate()
              }}
            >
              <LogOutGlassIcon size="1.4em" />
              {t('shell.account.signOut')}
            </DropdownMenuItem>
          </div>
          <div className="border-t border-foreground/10 p-2">
            <StatusRow />
          </div>
        </DropdownMenuContent>
      </DropdownMenu>
      <div className="flex shrink-0 items-center group-data-[collapsible=icon]:hidden">
        <FooterTip label={t('shell.accountMenu.settings')}>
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
        <FooterTip label={t('shell.accountMenu.help')}>
          <Link
            to="/help"
            aria-label={t('shell.accountMenu.help')}
            className={FOOTER_BUTTON}
          >
            <BookOpenGlassIcon aria-hidden="true" />
          </Link>
        </FooterTip>
        {showCustomize ? (
          <FooterTip label={t('shell.accountMenu.customize')}>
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
