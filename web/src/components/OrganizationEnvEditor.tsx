import {
  organizationEnvQueryKey,
  useOrganizationEnv,
  useSetOrganizationEnv,
} from '../queries/organizationEnv'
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

  return (
    <SharedEnvVarsEditor
      scope="organization"
      id={organizationId}
      queryKey={organizationEnvQueryKey(organizationId)}
      bare={bare}
      title="Shared env vars"
      description="Inherited by every project filed under this organization, and by extension every app in those projects. A project or app declaring the same key overrides the value set here."
      emptyMessage="No shared env vars set."
      pastePlaceholder="LOG_LEVEL=info"
      values={env}
      setEnv={setEnv}
    />
  )
}
