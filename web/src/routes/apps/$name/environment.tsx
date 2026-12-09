import { lazy, Suspense, useState } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ChevronDownGlassIcon } from '@thesvg/ui-react'
import { useApp } from '../../../queries/apps'
import {
  EnvironmentEditor,
  type EnvFocusRequest,
} from '../../../components/env/EnvironmentEditor'
import { SecretLeaksSection } from '../../../components/env/SecretLeaksSection'
import { SecretRotationSection } from '../../../components/env/SecretRotationSection'
import { AppFilesCard } from '../../../components/AppFilesCard'
import { EnvHealthCard } from '../../../components/env/EnvHealthCard'
import { EnvActivityPanel } from '../../../components/EnvActivityPanel'
import { PreviewEnvOverridesEditor } from '../../../components/PreviewEnvOverridesEditor'
import { BranchEnvOverridesEditor } from '../../../components/BranchEnvOverridesEditor'
import { AppEnvCompareCard } from '../../../components/AppEnvCompareCard'
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'

const EnvContractCard = lazy(() =>
  import('../../../components/env/EnvContractCard').then((m) => ({
    default: m.EnvContractCard,
  })),
)

// Reads app data from the query cache the parent layout route's loader primed.
export const Route = createFileRoute('/apps/$name/environment')({
  component: EnvironmentSection,
})

function EnvironmentSection() {
  const { name } = Route.useParams()
  const { data: app } = useApp(name)
  const { t } = useTranslation('envEditor')
  const [request, setRequest] = useState<EnvFocusRequest | null>(null)

  return (
    <div className="space-y-6">
      <EnvironmentEditor app={app} request={request} />
      <Suspense fallback={null}>
        <EnvContractCard
          app={app}
          onFix={(req) => {
            setRequest((prev) => ({ ...req, nonce: (prev?.nonce ?? 0) + 1 }))
          }}
        />
      </Suspense>
      <SecretLeaksSection appName={app.name} />
      <SecretRotationSection appName={app.name} />
      <AppFilesCard appName={app.name} />
      <EnvHealthCard appName={app.name} />
      <EnvActivityPanel appName={app.name} />
      <Collapsible>
        <CollapsibleTrigger className="group/advanced flex items-start justify-between gap-3 py-1">
          <span className="space-y-0.5">
            <span className="block text-sm font-medium">
              {t('advanced.title')}
            </span>
            <span className="block text-xs text-muted-foreground">
              {t('advanced.description')}
            </span>
          </span>
          <ChevronDownGlassIcon
            aria-hidden
            className="mt-1 size-5 transition-transform group-data-[panel-open]/advanced:rotate-180"
          />
        </CollapsibleTrigger>
        <CollapsiblePanel className="space-y-6 pt-4">
          <PreviewEnvOverridesEditor
            appName={app.name}
            overrides={app.preview_env_overrides}
            envKeys={Object.keys(app.env ?? {})}
          />
          <BranchEnvOverridesEditor appName={app.name} />
          <AppEnvCompareCard app={app} />
        </CollapsiblePanel>
      </Collapsible>
    </div>
  )
}
