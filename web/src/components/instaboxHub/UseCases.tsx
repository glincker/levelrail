import {
  ArchiveRestoreGlassIcon,
  BotGlassIcon,
  HammerGlassIcon,
  LayersGlassIcon,
} from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { SandboxBadge } from '../sandbox/SandboxBadge'

const CASES = [
  { id: 'restore', icon: ArchiveRestoreGlassIcon },
  { id: 'preview', icon: BotGlassIcon },
  { id: 'compose', icon: LayersGlassIcon },
  { id: 'build', icon: HammerGlassIcon },
] as const

export function UseCases() {
  const t = useUntypedNamespaceT('instabox')
  return (
    <section
      aria-labelledby="sandbox-use-cases"
      className="space-y-4 border-t border-border pt-6"
    >
      <h2
        id="sandbox-use-cases"
        className="text-lg font-semibold tracking-tight text-balance"
      >
        {t('useCases.title')}
      </h2>
      <ul className="grid gap-x-8 gap-y-5 sm:grid-cols-2 xl:grid-cols-4">
        {CASES.map(({ id, icon: Icon }) => (
          <li key={id} className="flex gap-3">
            <Icon
              aria-hidden="true"
              className="size-7 shrink-0 text-muted-foreground"
            />
            <div className="min-w-0 space-y-1">
              <div className="flex flex-wrap items-center gap-2">
                <h3 className="text-sm font-medium">
                  {t(`useCases.${id}.title`)}
                </h3>
                <SandboxBadge kind="planned" label={t('useCases.planned')} />
              </div>
              <p className="text-sm text-pretty text-muted-foreground">
                {t(`useCases.${id}.body`)}
              </p>
            </div>
          </li>
        ))}
      </ul>
    </section>
  )
}

// ref: 33b0ab7dceb0
