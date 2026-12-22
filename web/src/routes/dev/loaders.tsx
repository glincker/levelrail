import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  LevelrailLoader,
  type LoaderSize,
} from '@/components/ui/levelrail-loader'
import { Button } from '@/components/ui/button'

export const Route = createFileRoute('/dev/loaders')({
  component: LoaderSpecimen,
})

const SIZES: LoaderSize[] = ['inline', 'row', 'page']

// DEV only: the brand loader at every size, on each surface it ships on.
function LoaderSpecimen() {
  const { t } = useTranslation('common')
  const label = t('loader.label')
  return (
    <div className="space-y-8 p-6">
      <h1 className="text-lg font-semibold">{label}</h1>
      <section aria-label={label} className="flex flex-wrap items-end gap-8">
        {SIZES.map((s) => (
          <figure key={s} className="flex flex-col items-center gap-2">
            <LevelrailLoader size={s} />
            <figcaption className="text-xs text-muted-foreground">
              {s}
            </figcaption>
          </figure>
        ))}
      </section>
      <section aria-label={label} className="flex flex-wrap items-center gap-4">
        <Button loading>{label}</Button>
        <Button variant="outline" loading>
          {label}
        </Button>
        <span className="inline-flex items-center gap-2 text-sm text-muted-foreground">
          <LevelrailLoader size="inline" decorative />
          {label}
        </span>
        <div className="flex min-h-40 min-w-64 items-center justify-center rounded-container border border-border">
          <LevelrailLoader size="page" decorative />
        </div>
      </section>
    </div>
  )
}

// ref: acebbf6533c7
