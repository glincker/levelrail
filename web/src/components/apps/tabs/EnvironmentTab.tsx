import { lazy, Suspense, useState } from 'react'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { Button } from '@/components/ui/button'
import { useAppBranchEnvOverrides } from '../../../queries/appBranchEnv'
import { useApp } from '../../../queries/apps'
import {
  EnvironmentEditor,
  type EnvFocusRequest,
} from '../../env/EnvironmentEditor'
import { SecretLeaksSection } from '../../env/SecretLeaksSection'
import { SecretRotationSection } from '../../env/SecretRotationSection'
import { EnvHealthCard } from '../../env/EnvHealthCard'
import { RunLocallyCard } from '../../env/RunLocallyCard'
import { RequireRefNotice } from '../../env/RequireRefNotice'
import { RequestSecretDialog } from '../../env/RequestSecretDialog'
import { CodeEnvCard } from '../../env/CodeEnvCard'
import { AppRefPicker } from '../../env/AppRefPicker'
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
  const [advanced, setAdvanced] = useState(false)
  const branches = useAppBranchEnvOverrides(name).data

  return (
    <div className="space-y-6">
      {/* env_dirty has its own restart alert in the editor; this covers the rest. */}
      {app.env_dirty ? null : <PendingChangesNotice appName={name} />}
      <RequireRefNotice app={app} />
      <EnvironmentEditor app={app} request={request} />
      <AppRefPicker appName={app.name} />
      <RequestSecretDialog appName={app.name} />
      <Suspense fallback={null}>
        <EnvContractCard
          app={app}
          onFix={(req) => {
            setRequest((prev) => ({ ...req, nonce: (prev?.nonce ?? 0) + 1 }))
          }}
        />
      </Suspense>
      <CodeEnvCard appName={app.name} />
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
      <Collapsible open={advanced} onOpenChange={setAdvanced}>
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div className="min-w-0 space-y-0.5">
            <p className="text-sm font-medium">{t('advanced.title')}</p>
            <p className="text-xs text-muted-foreground">
              {t('advanced.description')}
            </p>
            <p className="text-xs">
              {t('advanced.counts', {
                preview: Object.keys(app.preview_env_overrides ?? {}).length,
                branch: branches?.length ?? 0,
              })}
            </p>
          </div>
          <CollapsibleTrigger
            className="w-auto"
            render={<Button type="button" variant="outline" size="sm" />}
          >
            {advanced ? t('advanced.hide') : t('advanced.show')}
          </CollapsibleTrigger>
        </div>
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
