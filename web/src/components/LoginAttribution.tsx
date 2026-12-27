import type { SVGProps } from 'react'
import { useTranslation } from 'react-i18next'
import { StudioMark } from './StudioMark'

const STUDIO_URL = 'https://glinr.com'
const THEAUTH_URL = 'https://github.com/glincker/theauth'

// thesvg.org slug "theauth", mono variant.
function TheAuthMark(props: SVGProps<SVGSVGElement>) {
  return (
    <svg viewBox="0 0 64 64" fill="none" aria-hidden="true" {...props}>
      <rect
        width="58"
        height="58"
        x="3"
        y="3"
        stroke="currentColor"
        strokeWidth="3"
        rx="17"
      />
      <rect
        width="37"
        height="37"
        x="13.5"
        y="13.5"
        stroke="currentColor"
        strokeOpacity=".7"
        strokeWidth="3"
        rx="10.845"
      />
      <rect
        width="16"
        height="16"
        x="24"
        y="24"
        stroke="currentColor"
        strokeOpacity=".5"
        strokeWidth="3"
        rx="4.69"
      />
      <rect width="8" height="8" x="28" y="28" fill="currentColor" rx="2.64" />
    </svg>
  )
}

const linkClass =
  'inline-flex items-center gap-1.5 max-sm:min-h-10 rounded-sm transition-colors hover:text-foreground focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring'

export function LoginAttribution() {
  const { t } = useTranslation('signIn')
  return (
    <div className="flex w-full items-center justify-between gap-2 text-xs text-muted-foreground">
      <a
        href={THEAUTH_URL}
        target="_blank"
        rel="noopener noreferrer"
        aria-label={t('attribution.theAuthLabel')}
        className={linkClass}
      >
        <TheAuthMark className="size-3.5" />
        <span>{t('attribution.poweredBy', { name: 'TheAuth' })}</span>
      </a>
      <a
        href={STUDIO_URL}
        target="_blank"
        rel="noopener noreferrer"
        aria-label={t('attribution.studioLabel')}
        className={linkClass}
      >
        <StudioMark className="size-5 text-foreground" />
        <span className="font-display text-sm font-semibold tracking-tight text-foreground">
          GLINR Studios
        </span>
      </a>
    </div>
  )
}
