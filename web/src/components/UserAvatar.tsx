import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { avatarInitials, avatarTone } from '../lib/avatar'
import { avatarUrlFor, misses } from '../lib/avatarMisses'
import { GeneratedAvatar } from './GeneratedAvatar'
import type { AvatarStyle } from '../lib/generatedAvatar'
import { cn } from '@/lib/utils'

const SIZES = {
  xs: 'size-7 text-xs',
  xl: 'size-[88px] text-3xl',
  sm: 'size-8 text-xs',
  md: 'size-12 text-base',
  lg: 'size-16 text-xl',
} as const

export interface UserAvatarProps {
  userId?: string
  /** Overrides the per-user route, used for the signed-in user's own photo. */
  src?: string
  /** Changes after an upload or removal so the browser refetches. */
  version?: number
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
  const url = base && version > 0 ? `${base}?v=${String(version)}` : base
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
      {avatarStyle ? (
        <GeneratedAvatar
          id={userId ?? base ?? name}
          name={name}
          style={avatarStyle}
        />
      ) : (
        <span aria-hidden="true">{avatarInitials(name)}</span>
      )}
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
