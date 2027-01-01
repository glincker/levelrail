import { Link } from '@tanstack/react-router'
import { LayersGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import type { DeployAttempt } from '../types/deployAttempt'

/** Says a build ran without its remote cache, which makes it slower. */
export function CacheWarningNote({
  appName,
  attempt,
}: {
  appName: string
  attempt: DeployAttempt & { cache_warning?: string }
}) {
  const t = useUntypedNamespaceT('appBuildCache')
  if (!attempt.cache_warning) {
    return null
  }
  return (
    <p className="flex flex-wrap items-center gap-x-2 gap-y-1 rounded-xl border border-tone-warning-border bg-tone-warning-soft px-3 py-2 text-sm break-words text-foreground">
      <LayersGlassIcon className="size-5" aria-hidden="true" />
      <span className="min-w-0">
        {t('warning', { message: attempt.cache_warning })}
      </span>
      <Link
        to="/apps/$name/deploy-settings"
        params={{ name: appName }}
        search={{ panel: 'buildCache' }}
        className="underline underline-offset-2"
      >
        {t('settingsLink')}
      </Link>
    </p>
  )
}

// ref: 66d96ec9e377
