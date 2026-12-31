import {
  environmentEnvQueryKey,
  useEnvironmentEnv,
  useSetEnvironmentEnv,
} from '../queries/environmentEnv'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import { SharedEnvVarsEditor } from './env/SharedEnvVarsEditor'

// The tier between the owning project's own shared env vars and every
// app tagged with this environment, per internal/reconcile/application's
// resolveEnv.
export function EnvironmentEnvEditor({
  environmentId,
}: Readonly<{
  environmentId: string
}>) {
  const { data: env } = useEnvironmentEnv(environmentId)
  const setEnv = useSetEnvironmentEnv(environmentId)
  const t = useUntypedNamespaceT('envEditor')

  return (
    <SharedEnvVarsEditor
      scope="environment"
      id={environmentId}
      queryKey={environmentEnvQueryKey(environmentId)}
      title={t('shared.title')}
      description={t('shared.environment')}
      emptyMessage={t('shared.empty')}
      pastePlaceholder="LOG_LEVEL=info"
      values={env}
      setEnv={setEnv}
    />
  )
}
