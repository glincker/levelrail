import { lazy, Suspense, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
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

const AccountMenuBody = lazy(() => import('../shell/AccountMenuBody'))
const SidebarCustomizeDialog = lazy(() =>
  import('../shell/SidebarCustomizeDialog').then((m) => ({
    default: m.SidebarCustomizeDialog,
  })),
)

// Avatar menu for the Canvas top bar; the body is the same one the Classic sidebar opens.
export function CanvasAccountMenu() {
  const { t } = useTranslation()
  const brand = useBrand()
  const username = useAuthUsername()
  const logout = useLogout()
  const session = useQuery(sessionQueryOptions()).data
  const avatarVersion = useSelfAvatarVersion()
  const [avatarStyle] = useSelfAvatarStyle(username ?? '')
  const teams = useQuery(teamListQueryOptions()).data
  const [customizeOpen, setCustomizeOpen] = useState(false)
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
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          aria-label={t('shell.accountMenu.account')}
          className="inline-flex size-9 max-md:size-11 items-center justify-center rounded-full outline-hidden focus-visible:ring-2 focus-visible:ring-ring"
        >
          {avatar}
        </DropdownMenuTrigger>
        <DropdownMenuContent side="bottom" align="end" className="w-72 p-0">
          <Suspense fallback={<div className="h-48" />}>
            <AccountMenuBody
              avatar={avatar}
              name={name}
              email={email}
              role={role || undefined}
              collapsed
              showCustomize={false}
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
      {customizeOpen ? (
        <Suspense fallback={null}>
          <SidebarCustomizeDialog
            open={customizeOpen}
            onOpenChange={setCustomizeOpen}
          />
        </Suspense>
      ) : null}
    </>
  )
}

// ref: 7f7ef3581e75
