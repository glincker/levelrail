import {
  environmentEnvQueryKey,
  useEnvironmentEnv,
  useSetEnvironmentEnv,
} from '../queries/environmentEnv'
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

  return (
    <SharedEnvVarsEditor
      scope="environment"
      id={environmentId}
      queryKey={environmentEnvQueryKey(environmentId)}
      title="Shared env vars"
      description="Inherited by every app tagged with this environment, overriding the owning project's own shared env vars. An app declaring the same key overrides the value set here."
      emptyMessage="No shared env vars set."
      pastePlaceholder="LOG_LEVEL=info"
      values={env}
      setEnv={setEnv}
    />
  )
}
