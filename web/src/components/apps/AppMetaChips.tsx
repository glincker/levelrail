import { useTranslation } from 'react-i18next'
import {
  FlaskConicalGlassIcon,
  GlobeGlassIcon,
  PackageGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { TemplateLogo } from '../TemplateLogo'
import { logoIdForImage } from '../../lib/imageLogo'
import { KindBadge, RestartChip } from './AppKindCard'
import { BrandIcon, isBrandIconName } from '../BrandIcon'
import { isBackendKind } from '../../lib/appKind'
import type { AppListEntry } from '../../types/appDetail'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { ClipReveal } from '@/components/ui/ClipReveal'

export function AppLogo({ image, icon }: { image: string; icon?: string }) {
  return (
    <span className="flex size-7 shrink-0 items-center justify-center text-muted-foreground">
      {icon && isBrandIconName(icon) ? (
        <BrandIcon name={icon} className="size-5" />
      ) : (
        <TemplateLogo
          id={logoIdForImage(image) ?? ''}
          className="size-5"
          fallback={<PackageGlassIcon className="size-6" aria-hidden="true" />}
        />
      )}
    </span>
  )
}

// Static sites have no image to show, so the Pages treatment hides it.
export function AppMetaChips({
  app,
  isStatic = false,
}: {
  app: AppListEntry
  isStatic?: boolean
}) {
  const { t: tp } = useTranslation('panelCopy')
  const domain = app.domains?.[0]
  const extra = (app.domains?.length ?? 0) - 1
  return (
    <span className="flex min-w-0 flex-nowrap items-center gap-1 overflow-hidden">
      {isBackendKind(app.app_kind) ? <KindBadge kind={app.app_kind} /> : null}
      <RestartChip summary={app.summary} />
      {app.is_trial ? (
        <Badge variant="accent" className="gap-1 px-1.5 py-0">
          <FlaskConicalGlassIcon
            className="size-4.5 shrink-0"
            aria-hidden="true"
          />
          {tp('more.trial')}
        </Badge>
      ) : null}
      {app.environment_name ? (
        <Badge variant="muted" className="px-1.5 py-0">
          {app.environment_name}
        </Badge>
      ) : null}
      {domain ? (
        <Badge
          variant="outline"
          title={domain}
          className="max-w-44 gap-1 px-1.5 py-0 text-muted-foreground"
        >
          <GlobeGlassIcon className="size-4.5 shrink-0" aria-hidden="true" />
          <TruncatedText as="span" text={domain} className="truncate" />
          {extra > 0 ? <span>+{extra}</span> : null}
        </Badge>
      ) : null}
      {isStatic ? null : (
        <span className="max-w-48 truncate font-mono text-xs text-muted-foreground">
          <ClipReveal text={app.image} />
          {app.image}
        </span>
      )}
    </span>
  )
}
