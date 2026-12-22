import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  BookOpenGlassIcon,
  ChevronRightGlassIcon,
  CircleQuestionMarkGlassIcon,
  LayoutGridGlassIcon,
  ListChecksGlassIcon,
  LogOutGlassIcon,
  MessageCircleGlassIcon,
  MonitorGlassIcon,
  ContrastGlassIcon,
  MoonGlassIcon,
  RocketGlassIcon,
  SettingsGlassIcon,
  SlidersHorizontalGlassIcon,
  SquarePenGlassIcon,
  SunGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import {
  DropdownMenuItem,
  DropdownMenuLinkItem,
  DropdownMenuSeparator,
} from '@/components/ui/dropdown-menu'
import { cn } from '@/lib/utils'
import { TeamRoleBadge } from '../teams/TeamRoleBadge'
import type { TeamRole } from '../../queries/teams'
import { useTheme, type Theme } from '../ThemeProvider'
import { useQuickstartRestore } from '../../queries/meQuickstart'
import { useShellMode } from '../../hooks/useViewMode'
import { useUntypedNamespaceT } from '../../i18n/untypedNamespaceT'
import { useCanShowGuideBubble } from '../../lib/getStartedBubble'
import { InstallAppRow } from './InstallAppRow'
import { useAttentionSummary } from './useAttentionSummary'
import type { ReactNode } from 'react'
import { TruncatedText } from '@/components/ui/TruncatedText'

const THEMES: { value: Theme; icon: UiIcon }[] = [
  { value: 'system', icon: MonitorGlassIcon },
  { value: 'light', icon: SunGlassIcon },
  { value: 'dark', icon: MoonGlassIcon },
  { value: 'oled', icon: ContrastGlassIcon },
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
      <TruncatedText
        as="span"
        text={
          ok
            ? t('shell.accountMenu.allNormal')
            : t('shell.accountMenu.issues', { count })
        }
        className={cn(
          'min-w-0 flex-1 truncate',
          ok ? 'text-muted-foreground' : 'text-tone-danger',
        )}
      />
      <ChevronRightGlassIcon aria-hidden="true" className="!size-4" />
    </DropdownMenuLinkItem>
  )
}

export interface AccountMenuBodyProps {
  avatar: ReactNode
  name: string
  email?: string
  role?: TeamRole
  collapsed: boolean
  showCustomize: boolean
  onCustomize: () => void
  discussionsUrl?: string
  docsUrl?: string
  signingOut: boolean
  onSignOut: () => void
}

// The menu body loads on first open so its rows stay out of the first load.
export default function AccountMenuBody({
  avatar,
  name,
  email,
  role,
  collapsed,
  showCustomize,
  onCustomize,
  discussionsUrl,
  docsUrl,
  signingOut,
  onSignOut,
}: AccountMenuBodyProps) {
  const { t } = useTranslation()
  const { t: tg } = useTranslation('getStarted')
  const quickstart = useQuickstartRestore({
    done: tg('quickstart.shownAgain'),
    failed: tg('quickstart.showAgainFailed'),
  })
  const bubble = useCanShowGuideBubble()
  const tc = useUntypedNamespaceT('canvas')
  const shell = useShellMode()
  return (
    <>
      <div className="flex items-center gap-3 border-b border-foreground/10 px-3 py-3">
        {avatar}
        <span className="flex min-w-0 flex-1 flex-col">
          <span className="flex min-w-0 items-center gap-2">
            <TruncatedText
              as="span"
              text={name}
              className="truncate text-sm font-semibold"
            />
            {role ? <TeamRoleBadge role={role} /> : null}
          </span>
          {email ? (
            <TruncatedText
              as="span"
              text={email}
              className="truncate text-xs text-muted-foreground"
            />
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
        {collapsed ? (
          <>
            <DropdownMenuLinkItem render={<Link to="/settings" />}>
              <SettingsGlassIcon size="1.4em" />
              {t('shell.accountMenu.settings')}
            </DropdownMenuLinkItem>
            {showCustomize ? (
              <DropdownMenuItem
                onClick={() => {
                  onCustomize()
                }}
              >
                <SlidersHorizontalGlassIcon size="1.4em" />
                {t('shell.accountMenu.customize')}
              </DropdownMenuItem>
            ) : null}
          </>
        ) : null}
        {discussionsUrl ? (
          <DropdownMenuLinkItem
            render={
              <a href={discussionsUrl} target="_blank" rel="noreferrer" />
            }
          >
            <MessageCircleGlassIcon size="1.4em" />
            {t('shell.accountMenu.feedback')}
          </DropdownMenuLinkItem>
        ) : null}
        {shell.available ? (
          <DropdownMenuItem
            onClick={() => {
              shell.setMode(shell.mode === 'canvas' ? 'classic' : 'canvas')
            }}
          >
            <LayoutGridGlassIcon size="1.4em" />
            {shell.mode === 'canvas'
              ? tc('shell.switchToClassic')
              : tc('shell.switchToCanvas')}
          </DropdownMenuItem>
        ) : null}
        <ThemeRow />
        <DropdownMenuLinkItem render={<Link to="/settings/updates" />}>
          <SquarePenGlassIcon size="1.4em" />
          {t('shell.accountMenu.changelog')}
        </DropdownMenuLinkItem>
        {quickstart.canRestore ? (
          <DropdownMenuItem
            disabled={quickstart.pending}
            onClick={quickstart.restore}
          >
            <RocketGlassIcon size="1.4em" />
            {tg('quickstart.showAgain')}
          </DropdownMenuItem>
        ) : null}
        {bubble.can ? (
          <DropdownMenuItem onClick={bubble.show}>
            <ListChecksGlassIcon size="1.4em" />
            {tg('bubble.show')}
          </DropdownMenuItem>
        ) : null}
        <InstallAppRow />
        <DropdownMenuLinkItem render={<Link to="/help" />}>
          <CircleQuestionMarkGlassIcon size="1.4em" />
          {t('shell.accountMenu.help')}
        </DropdownMenuLinkItem>
        {docsUrl ? (
          <DropdownMenuLinkItem
            render={<a href={docsUrl} target="_blank" rel="noreferrer" />}
          >
            <BookOpenGlassIcon size="1.4em" />
            {t('shell.accountMenu.docs')}
          </DropdownMenuLinkItem>
        ) : null}
        <DropdownMenuSeparator />
        <DropdownMenuItem
          disabled={signingOut}
          onClick={() => {
            onSignOut()
          }}
        >
          <LogOutGlassIcon size="1.4em" />
          {t('shell.account.signOut')}
        </DropdownMenuItem>
      </div>
      <div className="border-t border-foreground/10 p-2">
        <StatusRow />
      </div>
    </>
  )
}

// ref: 1d44c85dcb54
