import { Suspense, lazy, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { avatarInitials, avatarTone } from '../lib/avatar'
import { avatarUrlFor, misses, photoUrl } from '../lib/avatarMisses'
import type { AvatarStyle } from '../lib/generatedAvatar'
import { cn } from '@/lib/utils'

// Only drawn for a style kept in this browser, so the art stays out of the first load.
const GeneratedAvatar = lazy(() =>
  import('./GeneratedAvatar').then((m) => ({ default: m.GeneratedAvatar })),
)

const SIZES = {
  xs: 'size-7 text-xs',
  xl: 'size-[88px] text-3xl',
  sm: 'size-8 text-xs',
  md: 'size-12 text-base',
  lg: 'size-16 text-xl',
} as const

// These sizes are covered by the server's small copy, also on dense screens.
const SMALL: ReadonlySet<string> = new Set(['xs', 'sm', 'md'])

export interface UserAvatarProps {
  userId?: string
  /** Overrides the per-user route, used for the signed-in user's own photo. */
  src?: string
  /** Names the photo in the URL, so a new one is fetched and an unchanged one is not. */
  version?: number | string
  name: string
  /** Generated art for the fallback chip; omitted keeps the initials. */
  avatarStyle?: AvatarStyle
  size?: keyof typeof SIZES
  className?: string
}

// A fixed-size chip with initials always underneath, so a slow or missing photo never shifts layout.
export function UserAvatar({
  userId,
  src,
  version = 0,
  name,
  avatarStyle,
  size = 'sm',
  className,
}: UserAvatarProps) {
  const { t } = useTranslation('account')
  const base = src ?? (userId ? avatarUrlFor(userId) : '')
  const url = photoUrl(base, version, SMALL.has(size))
  const [failed, setFailed] = useState<string | null>(null)
  const missed = base === '' || misses.has(base) || failed === url

  return (
    <span
      role={missed ? 'img' : undefined}
      aria-label={missed ? t('avatar.alt', { name }) : undefined}
      className={cn(
        'relative inline-flex shrink-0 items-center justify-center overflow-hidden rounded-full font-semibold select-none',
        SIZES[size],
        avatarTone(userId ?? name),
        className,
      )}
    >
      <span aria-hidden="true">{avatarInitials(name)}</span>
      {avatarStyle ? (
        <Suspense fallback={null}>
          <GeneratedAvatar
            id={userId ?? name}
            name={name}
            variant={avatarStyle}
          />
        </Suspense>
      ) : null}
      {missed ? null : (
        <img
          src={url}
          alt={t('avatar.alt', { name })}
          loading="lazy"
          decoding="async"
          referrerPolicy="no-referrer"
          className="absolute inset-0 size-full object-cover"
          onError={() => {
            misses.add(base)
            setFailed(url)
          }}
        />
      )}
    </span>
  )
}
