import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon, ShieldOffGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import {
  type LoginGateAllow,
  useAppLoginGate,
  useSetAppLoginGate,
} from '../queries/appLoginGate'

const PRESETS: LoginGateAllow[] = ['app_viewers', 'admins']

// One switch that puts the built-in sign-in in front of every domain of an app.
export function AppLoginGateControl({ appName }: { appName: string }) {
  const { t } = useTranslation('domains')
  const { data: gate } = useAppLoginGate(appName)
  const setGate = useSetAppLoginGate(appName)

  if (!gate) return null

  const inherited = Boolean(gate.inherited_from)
  const blocked = !gate.enabled && !gate.builtin_available
  const Icon = gate.enabled ? ShieldCheckGlassIcon : ShieldOffGlassIcon
  const id = `login-gate-${appName}`

  function save(enabled: boolean, allow: LoginGateAllow) {
    setGate.mutate(
      { enabled, allow },
      { onError: (err) => toast.add({ title: err.message, type: 'error' }) },
    )
  }

  return (
    <div className="space-y-2 rounded-md border border-border bg-muted/30 p-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 items-center gap-2">
          <Icon className="size-4.5 shrink-0" />
          <div className="min-w-0">
            <label htmlFor={id} className="text-sm font-medium">
              {t('loginGate.title')}
            </label>
            <p className="text-xs text-muted-foreground">
              {inherited
                ? t('loginGate.inherited')
                : t('loginGate.description')}
            </p>
          </div>
        </div>
        <div className="flex items-center gap-3">
          <select
            aria-label={t('loginGate.allowLabel')}
            className="rounded-md border border-border bg-background px-2 py-1 text-sm"
            value={gate.allow}
            disabled={inherited || setGate.isPending}
            onChange={(e) =>
              save(gate.enabled, e.target.value as LoginGateAllow)
            }
          >
            {PRESETS.map((preset) => (
              <option key={preset} value={preset}>
                {t(`loginGate.allow.${preset}`)}
              </option>
            ))}
          </select>
          <Switch
            id={id}
            checked={gate.enabled}
            disabled={inherited || blocked || setGate.isPending}
            onCheckedChange={(on) => save(on, gate.allow)}
          />
        </div>
      </div>
      {blocked ? (
        <p className="text-xs text-muted-foreground">
          {t('loginGate.unavailable')}
        </p>
      ) : null}
      {gate.enabled && gate.warnings.length > 0 ? (
        <Alert variant="destructive">
          <AlertDescription>{t('loginGate.bypass')}</AlertDescription>
        </Alert>
      ) : null}
    </div>
  )
}

// ref: ead7001be1e1
