import { MASKED_VALUE } from '../../lib/envRows'
import type { AppDetail } from '../../types/appDetail'
import type { TemplateAccess } from '../../types/compose'

const GENERATED_KEY = /^SERVICE_(PASSWORD|USER|FQDN)_/

/** A recorded template id marks a template app; older apps fall back to generated service keys or the trial flag. */
export function hasTemplateAccess(app: AppDetail): boolean {
  return (
    (app.template_id ?? '') !== '' ||
    app.is_trial === true ||
    (app.secret_env ?? []).some((key) => GENERATED_KEY.test(key))
  )
}

/** True for the service of a template stack that serves its login page. */
export function isLoginService(name: string, access?: TemplateAccess): boolean {
  return access !== undefined && name.endsWith(`-${access.service}`)
}

/** The login name, or the variable that holds it when its value is not readable. */
export function templateUsername(
  app: Pick<AppDetail, 'env' | 'secret_env'>,
  access: TemplateAccess,
): string {
  const key = access.username_env
  if (!key) return access.username ?? ''
  const value = app.env?.[key]
  const hidden = (app.secret_env ?? []).includes(key) || value === MASKED_VALUE
  return hidden || !value ? key : value
}
