import {
  projectEnvQueryKey,
  useProjectEnv,
  useSetProjectEnv,
} from '../queries/projectEnv'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import { SharedEnvVarsEditor } from './env/SharedEnvVarsEditor'

// The tier between the owning organization's own shared env vars and
// every app filed under this project, per internal/reconcile/
// application's resolveEnv: applied after the organization layer, so a
// project default overrides a same-named organization default, and
// before an environment's own shared env vars and the app's own Env,
// both of which override this project's.
export function ProjectEnvEditor({ projectId }: { projectId: string }) {
  const { data: env } = useProjectEnv(projectId)
  const setEnv = useSetProjectEnv(projectId)
  const t = useUntypedNamespaceT('envEditor')

  return (
    <SharedEnvVarsEditor
      scope="project"
      id={projectId}
      queryKey={projectEnvQueryKey(projectId)}
      title={t('shared.title')}
      description={t('shared.project')}
      emptyMessage={t('shared.empty')}
      pastePlaceholder="LOG_LEVEL=info"
      values={env}
      setEnv={setEnv}
    />
  )
}
