import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { cn } from '@/lib/utils'
import {
  ORG_ACCENT_IDS,
  ORG_BANNER_IDS,
  type OrgAccentId,
  type OrgBannerId,
} from '@/lib/orgPresets'

// Decorative strip; the art comes from data-org-banner in index.css.
export function OrgBanner({
  banner,
  accent,
  className,
}: {
  banner: OrgBannerId
  accent: OrgAccentId
  className?: string
}) {
  return (
    <div
      aria-hidden="true"
      data-org-banner={banner}
      data-org-accent={accent}
      className={cn('h-24 w-full sm:h-[140px]', className)}
    />
  )
}

function Swatch({
  selected,
  label,
  onSelect,
  children,
  className,
}: {
  selected: boolean
  label: string
  onSelect: () => void
  children?: React.ReactNode
  className?: string
}) {
  return (
    <button
      type="button"
      role="radio"
      aria-checked={selected}
      aria-label={label}
      title={label}
      onClick={onSelect}
      className={cn(
        'rounded-md ring-offset-2 ring-offset-background outline-none focus-visible:ring-2 focus-visible:ring-ring',
        selected ? 'ring-2 ring-foreground' : 'ring-1 ring-foreground/15',
        className,
      )}
    >
      {children}
    </button>
  )
}

export interface OrgDesignPickerProps {
  banner: OrgBannerId
  accent: OrgAccentId
  onBanner: (id: OrgBannerId) => void
  onAccent: (id: OrgAccentId) => void
}

// Shared by Edit profile and New organization.
export function OrgDesignPicker({
  banner,
  accent,
  onBanner,
  onAccent,
}: OrgDesignPickerProps) {
  const { t } = useTranslation('settings')
  const uid = useId()
  return (
    <div className="space-y-3">
      <div className="space-y-1.5">
        <p id={`${uid}-banner`} className="text-sm font-medium">
          {t('organizationDetail.banner')}
        </p>
        <div
          role="radiogroup"
          aria-labelledby={`${uid}-banner`}
          className="flex flex-wrap gap-2"
        >
          {ORG_BANNER_IDS.map((id) => (
            <Swatch
              key={id}
              selected={id === banner}
              label={t(`organizationDetail.bannerNames.${id}`)}
              onSelect={() => {
                onBanner(id)
              }}
              className="h-8 w-14"
            >
              <span
                data-org-banner={id}
                className="block size-full rounded-md"
              />
            </Swatch>
          ))}
        </div>
      </div>
      <div className="space-y-1.5">
        <p id={`${uid}-accent`} className="text-sm font-medium">
          {t('organizationDetail.accent')}
        </p>
        <div
          role="radiogroup"
          aria-labelledby={`${uid}-accent`}
          className="flex flex-wrap gap-2"
        >
          {ORG_ACCENT_IDS.map((id) => (
            <Swatch
              key={id}
              selected={id === accent}
              label={t(`organizationDetail.accentNames.${id}`)}
              onSelect={() => {
                onAccent(id)
              }}
              className="size-7 rounded-full"
            >
              <span
                data-org-accent={id}
                className="block size-full rounded-full bg-(--org-accent-solid)"
              />
            </Swatch>
          ))}
        </div>
      </div>
    </div>
  )
}
