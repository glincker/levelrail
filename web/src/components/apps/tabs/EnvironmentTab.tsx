import { lazy, Suspense, useState } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { ChevronDownGlassIcon } from '@thesvg/ui-react'
import { useApp } from '../../../queries/apps'
import {
  EnvironmentEditor,
  type EnvFocusRequest,
} from '../../env/EnvironmentEditor'
import { SecretLeaksSection } from '../../env/SecretLeaksSection'
import { SecretRotationSection } from '../../env/SecretRotationSection'
import { EnvHealthCard } from '../../env/EnvHealthCard'
import { RunLocallyCard } from '../../env/RunLocallyCard'
import { EnvActivityPanel } from '../../EnvActivityPanel'
import { PreviewEnvOverridesEditor } from '../../PreviewEnvOverridesEditor'
import { BranchEnvOverridesEditor } from '../../BranchEnvOverridesEditor'
import { AppEnvCompareCard } from '../../AppEnvCompareCard'
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { PendingChangesNotice } from '../PendingChangesNotice'

const AppFilesCard = lazy(() =>
  import('../../AppFilesCard').then((m) => ({
    default: m.AppFilesCard,
  })),
)
const ConnectionsCard = lazy(() => import('../../addresses/ConnectionsCard'))

const EnvContractCard = lazy(() =>
  import('../../env/EnvContractCard').then((m) => ({
    default: m.EnvContractCard,
  })),
)

export function EnvironmentTab({ name }: { name: string }) {
  const { data: app } = useApp(name)
  const t = useUntypedNamespaceT('envEditor')
  const [request, setRequest] = useState<EnvFocusRequest | null>(null)

  return (
    <div className="space-y-6">
      {/* env_dirty has its own restart alert in the editor; this covers the rest. */}
      {app.env_dirty ? null : <PendingChangesNotice appName={name} />}
      <EnvironmentEditor app={app} request={request} />
      <Suspense fallback={null}>
        <EnvContractCard
          app={app}
          onFix={(req) => {
            setRequest((prev) => ({ ...req, nonce: (prev?.nonce ?? 0) + 1 }))
          }}
        />
      </Suspense>
      <RunLocallyCard appName={app.name} />
      <SecretLeaksSection appName={app.name} />
      <SecretRotationSection appName={app.name} />
      <Suspense fallback={null}>
        <AppFilesCard appName={app.name} />
      </Suspense>
      <EnvHealthCard appName={app.name} />
      <Suspense fallback={null}>
        <ConnectionsCard app={app.name} />
      </Suspense>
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

// ref: fca4ba8ffa2b
