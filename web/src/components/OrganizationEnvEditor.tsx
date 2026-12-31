import {
  organizationEnvQueryKey,
  useOrganizationEnv,
  useSetOrganizationEnv,
} from '../queries/organizationEnv'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import { SharedEnvVarsEditor } from './env/SharedEnvVarsEditor'

// The base layer every member project (and, once project_env_vars gets
// its own editor, every project's apps) inherits and can override, per
// internal/reconcile/application's resolveEnv.
export function OrganizationEnvEditor({
  organizationId,
  bare = false,
}: {
  organizationId: string
  bare?: boolean
}) {
  const { data: env } = useOrganizationEnv(organizationId)
  const setEnv = useSetOrganizationEnv(organizationId)
  const t = useUntypedNamespaceT('envEditor')

  return (
    <SharedEnvVarsEditor
      scope="organization"
      id={organizationId}
      queryKey={organizationEnvQueryKey(organizationId)}
      bare={bare}
      title={t('shared.title')}
      description={t('shared.organization')}
      emptyMessage={t('shared.empty')}
      pastePlaceholder="LOG_LEVEL=info"
      values={env}
      setEnv={setEnv}
    />
  )
}
