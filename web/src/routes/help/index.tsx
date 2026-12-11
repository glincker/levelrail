import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { CircleQuestionMarkGlassIcon } from '@thesvg/ui-react'
import { loadDocsManifest } from '../../lib/docsManifestLoader'
import { GlossaryList } from '../../components/help/GlossaryList'
import { HelpTaskCards } from '../../components/help/HelpTaskCards'

export const Route = createFileRoute('/help/')({
  loader: () => loadDocsManifest(),
  component: HelpIndexPage,
})

function HelpIndexPage() {
  const manifest = Route.useLoaderData()
  const { t } = useTranslation('help')

  return (
    <div className="space-y-6">
      <div className="flex items-start gap-3">
        <div className="mt-0.5 flex size-8 shrink-0 items-center justify-center rounded-lg bg-muted text-muted-foreground">
          <CircleQuestionMarkGlassIcon className="size-6" aria-hidden="true" />
        </div>
        <div>
          <h2 className="text-base font-semibold text-foreground">
            {t('index.title')}
          </h2>
          <p className="mt-1 text-sm text-muted-foreground">
            {t('index.description')}
          </p>
        </div>
      </div>

      <HelpTaskCards categories={manifest.categories} />

      <GlossaryList />
    </div>
  )
}
