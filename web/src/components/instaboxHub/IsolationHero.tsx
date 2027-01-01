import { KeyGlassIcon } from '@thesvg/ui-react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import sandboxMachine from '@/brand-assets/sandbox-machine.webp'
import { PageHero } from '@/components/ui/page-hero'

/** Says what a sandbox is, shown only until an account is connected. */
export function IsolationHero() {
  const t = useUntypedNamespaceT('instabox')
  return (
    <PageHero
      bands
      stats={
        // Lazy, so narrow screens that hide the art never download it.
        <img
          src={sandboxMachine}
          alt=""
          width={540}
          height={405}
          loading="lazy"
          className="hidden h-auto w-64 object-contain @4xl/hero:block"
        />
      }
    >
      <div className="space-y-3 @4xl/hero:pl-4">
        <h2 className="text-2xl font-semibold tracking-tight text-balance">
          {t('hero.title')}
        </h2>
        <p className="max-w-prose text-pretty text-muted-foreground">
          {t('hero.body')}
        </p>
        <p className="flex items-center gap-2 text-sm">
          <KeyGlassIcon
            aria-hidden="true"
            className="size-5 shrink-0 text-tone-accent"
          />
          {t('hero.key')}
        </p>
      </div>
    </PageHero>
  )
}

// ref: ee8586102913
