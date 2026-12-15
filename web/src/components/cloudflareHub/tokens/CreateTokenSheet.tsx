import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { useHubStepUp } from '../../../hooks/useHubStepUp'
import type { CloudflarePermission } from '../../../queries/cloudflareHub'
import {
  createToken,
  previewToken,
  tokensKey,
} from '../../../queries/cloudflareTokens'
import { useCloudflareZones } from '../../../queries/cloudflareZones'
import { chipClass } from '../r2/r2Model'
import { CopyChip } from '../CopyChip'
import {
  ACCOUNT_RESOURCE,
  DEFAULT_TTL,
  defaultTokenName,
  NO_TTL,
  TTL_CHOICES,
  toggle,
  tokenErrorMessage,
  tokenPresets,
  zoneResource,
} from './tokenModel'

// The value lives only in this component's state, so closing the sheet drops it.
export function CreateTokenSheet({
  perms,
  accountId,
  onClose,
}: Readonly<{
  perms: CloudflarePermission[]
  accountId: string
  onClose: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const qc = useQueryClient()
  const zones = useCloudflareZones(true)
  const presets = tokenPresets(perms)
  const [name, setName] = useState(() =>
    defaultTokenName(window.location.hostname),
  )
  const [groups, setGroups] = useState<string[]>([])
  const [resources, setResources] = useState<string[]>([])
  const [ttl, setTtl] = useState<number>(DEFAULT_TTL)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [secret, setSecret] = useState<string | null>(null)
  const stepUp = useHubStepUp('cloudflare', (e) =>
    setError(tokenErrorMessage(e, t)),
  )
  const body = {
    name: name.trim(),
    permission_groups: groups,
    resources,
    ...(ttl === NO_TTL ? {} : { ttl_days: ttl }),
  }
  const ready = body.name !== '' && groups.length > 0 && resources.length > 0

  const submit = async () => {
    setError('')
    setBusy(true)
    try {
      const plan = await previewToken(body)
      await stepUp.settle(
        async () => {
          const res = await createToken(body)
          setSecret(res.token.value)
          await qc.invalidateQueries({ queryKey: [...tokensKey] })
        },
        plan.step_up?.required ? plan.step_up.reason : undefined,
        plan.step_up?.required === true,
      )
    } catch (e) {
      setError(tokenErrorMessage(e, t))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-lg">
        <SheetHeader>
          <SheetTitle>{t('tokens.createTitle')}</SheetTitle>
          <SheetDescription>{t('tokens.createBody')}</SheetDescription>
        </SheetHeader>
        {secret === null ? (
          <div className="grid gap-4 px-4 pb-4" aria-live="polite">
            <div className="flex flex-wrap items-end gap-3">
              <div className="grid min-w-40 flex-1 gap-1.5">
                <Label htmlFor="cf-token-name">{t('tokens.name')}</Label>
                <Input
                  id="cf-token-name"
                  value={name}
                  maxLength={64}
                  onChange={(e) => setName(e.target.value)}
                />
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="cf-token-ttl">{t('tokens.ttl')}</Label>
                <NativeSelect
                  id="cf-token-ttl"
                  value={String(ttl)}
                  onChange={(e) => setTtl(Number(e.target.value))}
                >
                  {TTL_CHOICES.map((d) => (
                    <option key={d} value={d}>
                      {t('tokens.ttlDays', { days: d })}
                    </option>
                  ))}
                  <option value={NO_TTL}>{t('tokens.ttlNone')}</option>
                </NativeSelect>
              </div>
            </div>
            <fieldset className="grid gap-2">
              <legend className="text-xs text-muted-foreground">
                {t('tokens.presets')}
              </legend>
              <div className="flex flex-wrap gap-1.5">
                {presets.map((p) => {
                  const on = p.groups.every((g) => groups.includes(g))
                  return (
                    <button
                      key={p.feature}
                      type="button"
                      aria-pressed={on}
                      className={chipClass(on)}
                      onClick={() =>
                        setGroups((cur) =>
                          on
                            ? cur.filter((g) => !p.groups.includes(g))
                            : [...new Set([...cur, ...p.groups])],
                        )
                      }
                    >
                      {t(`features.${p.feature}`, { defaultValue: p.feature })}
                    </button>
                  )
                })}
              </div>
            </fieldset>
            <fieldset className="grid gap-2">
              <legend className="text-xs text-muted-foreground">
                {t('tokens.permissions')}
              </legend>
              <div className="flex flex-wrap gap-1.5">
                {perms.map((p) => (
                  <button
                    key={p.name}
                    type="button"
                    aria-pressed={groups.includes(p.name)}
                    className={chipClass(groups.includes(p.name))}
                    onClick={() => setGroups((cur) => toggle(cur, p.name))}
                  >
                    {p.name}
                  </button>
                ))}
              </div>
            </fieldset>
            <fieldset className="grid gap-2">
              <legend className="text-xs text-muted-foreground">
                {t('tokens.resources')}
              </legend>
              <div className="flex flex-wrap gap-1.5">
                {accountId ? (
                  <button
                    type="button"
                    aria-pressed={resources.includes(ACCOUNT_RESOURCE)}
                    className={chipClass(resources.includes(ACCOUNT_RESOURCE))}
                    onClick={() =>
                      setResources((cur) => toggle(cur, ACCOUNT_RESOURCE))
                    }
                  >
                    {t('tokens.wholeAccount')}
                  </button>
                ) : null}
                {(zones.data?.zones ?? []).map((z) => {
                  const r = zoneResource(z.id)
                  return (
                    <button
                      key={z.id}
                      type="button"
                      aria-pressed={resources.includes(r)}
                      className={chipClass(resources.includes(r))}
                      onClick={() => setResources((cur) => toggle(cur, r))}
                    >
                      {z.name}
                    </button>
                  )
                })}
              </div>
            </fieldset>
            {error ? (
              <p role="alert" className="text-sm text-destructive">
                {error}
              </p>
            ) : null}
          </div>
        ) : (
          <div className="grid gap-3 px-4 pb-4" role="status">
            <p className="text-sm font-medium">{t('tokens.secretWarning')}</p>
            <CopyChip scope={secret} label={t('tokens.copyToken')} />
          </div>
        )}
        <SheetFooter className="flex-row justify-end">
          {secret === null ? (
            <>
              <Button type="button" variant="ghost" onClick={onClose}>
                {t('cancel')}
              </Button>
              <Button
                type="button"
                disabled={!ready || busy}
                onClick={() => void submit()}
              >
                {busy ? t('tokens.creating') : t('tokens.create')}
              </Button>
            </>
          ) : (
            <Button type="button" onClick={onClose}>
              {t('tokens.done')}
            </Button>
          )}
        </SheetFooter>
        {stepUp.dialog}
      </SheetContent>
    </Sheet>
  )
}

// ref: a9d9e56f1290
