import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { NativeSelect } from '@/components/ui/native-select'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { toast } from '@/components/ui/toast'
import { cn } from '@/lib/utils'
import { hubStepUpMessage, useHubStepUp } from '../../../hooks/useHubStepUp'
import {
  grantDryRun,
  isGrantExists,
  isNoEscalation,
  canDo,
  useCreateGrant,
  useGrantsMe,
  useUpdateGrant,
  type Grant,
  type GrantAction,
  type GrantPlan,
  type GrantTier,
} from '../../../queries/cloudflareGrants'
import { hasCode } from '../../../queries/cloudflareApi'
import type { CloudflareZone } from '../../../queries/cloudflareZones'
import { teamListQueryOptions } from '../../../queries/teams'
import { ActionChip, ScopeChip } from './GrantChips'
import {
  defaultScope,
  EXPIRY_CHOICES,
  expiryToIso,
  flatKey,
  PRESETS,
  presetActions,
  scopeForPreset,
  scopeOptions,
  scopeLabel,
  type ExpiryChoice,
} from './grantModel'

const TIERS: readonly GrantTier[] = ['read', 'write', 'write:sensitive']
const TIER_KEY: Record<GrantTier, string> = {
  read: 'read',
  write: 'write',
  'write:sensitive': 'sensitive',
}

const chipClass = (on: boolean) =>
  cn(
    'inline-flex h-7 items-center rounded-glinr-pill px-3 text-xs font-medium transition-colors motion-reduce:transition-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none',
    on
      ? 'bg-foreground text-background'
      : 'bg-muted text-muted-foreground hover:text-foreground',
  )

export function GrantSheet({
  grant,
  actions,
  zones,
  fixedTeamId,
  onOpenExisting,
  onClose,
}: Readonly<{
  grant?: Grant
  actions: GrantAction[]
  zones: CloudflareZone[]
  fixedTeamId?: string
  onOpenExisting: (teamId: string, scope: string) => void
  onClose: () => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const editing = grant !== undefined
  const teams = useQuery({ ...teamListQueryOptions(), retry: false })
  const create = useCreateGrant()
  const me = useGrantsMe()
  const update = useUpdateGrant()
  const [teamId, setTeamId] = useState(grant?.team_id ?? fixedTeamId ?? '')
  const [scope, setScope] = useState(grant?.scope ?? defaultScope(zones))
  const [picked, setPicked] = useState<string[]>(grant?.actions ?? [])
  const [expiry, setExpiry] = useState<ExpiryChoice>(editing ? 'keep' : 'never')
  const [plan, setPlan] = useState<GrantPlan | null>(null)
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [exists, setExists] = useState(false)
  const fail = (e: unknown) => {
    setExists(isGrantExists(e))
    if (isNoEscalation(e)) setError(t('grants.err.noEscalation'))
    else if (hasCode(e, 'missing_grant')) setError(t('grants.err.missingGrant'))
    else if (hasCode(e, 'forbidden')) setError(t('grants.err.forbidden'))
    else if (hasCode(e, 'team_not_found'))
      setError(t('grants.err.teamNotFound'))
    else if (hasCode(e, 'invalid_scope')) setError(t('grants.err.invalidScope'))
    else if (hasCode(e, 'action_not_grantable'))
      setError(t('grants.err.notGrantable'))
    else setError(hubStepUpMessage(e, t))
  }
  const stepUp = useHubStepUp('cloudflare', fail)
  const teamList = teams.data ?? []
  const effectiveTeam = teamId || teamList[0]?.id || ''
  const options = useMemo(() => scopeOptions(zones), [zones])
  // A non-root caller can only pass on what they hold on this scope or above it.
  const offered = actions.filter((a) => canDo(me.data, a.name, scope))
  const grouped = TIERS.map((tier) => ({
    tier,
    items: offered.filter((a) => a.tier === tier),
  })).filter((g) => g.items.length > 0)
  const tierOf = (name: string) =>
    actions.find((a) => a.name === name)?.tier ?? 'read'

  const invalidate = () => {
    setPlan(null)
    setError('')
    setExists(false)
  }
  const toggle = (name: string, on: boolean) => {
    invalidate()
    setPicked((p) =>
      on ? [...new Set([...p, name])] : p.filter((x) => x !== name),
    )
  }
  const applyPreset = (id: (typeof PRESETS)[number]['id']) => {
    const preset = PRESETS.find((p) => p.id === id)
    if (!preset) return
    invalidate()
    setPicked(presetActions(preset, actions))
    if (!editing) setScope((s) => scopeForPreset(preset, s, zones))
  }
  const sameAsPreset = (id: (typeof PRESETS)[number]['id']) => {
    const preset = PRESETS.find((p) => p.id === id)
    const want = preset ? presetActions(preset, actions) : []
    return (
      want.length > 0 &&
      want.length === picked.length &&
      want.every((w) => picked.includes(w))
    )
  }
  const input = () => ({
    team_id: effectiveTeam,
    scope,
    actions: picked,
    expires_at: expiryToIso(expiry, Date.now()) ?? undefined,
  })
  const preview = () => {
    setError('')
    setBusy(true)
    void grantDryRun(input())
      .then(setPlan)
      .catch(fail)
      .finally(() => setBusy(false))
  }
  const apply = async () => {
    if (editing) {
      await update.mutateAsync({
        id: grant.id,
        patch: {
          actions: picked,
          ...(expiry === 'keep'
            ? {}
            : { expires_at: expiryToIso(expiry, Date.now()) }),
        },
      })
      toast.add({ type: 'success', title: t('grants.updated') })
    } else {
      await create.mutateAsync(input())
      toast.add({ type: 'success', title: t('grants.created') })
    }
    onClose()
  }
  const confirm = () => {
    setError('')
    void stepUp.run(apply)
  }
  const canPreview = effectiveTeam !== '' && picked.length > 0 && !busy
  const body = (
    <>
      {editing ? null : (
        <div className="grid gap-3 sm:grid-cols-2">
          <label className="grid gap-1 text-xs text-muted-foreground">
            {t('grants.team')}
            <NativeSelect
              value={effectiveTeam}
              disabled={fixedTeamId !== undefined}
              onChange={(e) => {
                invalidate()
                setTeamId(e.target.value)
              }}
            >
              {teamList.map((tm) => (
                <option key={tm.id} value={tm.id}>
                  {tm.name}
                </option>
              ))}
            </NativeSelect>
          </label>
          <label className="grid gap-1 text-xs text-muted-foreground">
            {t('grants.scopeLabel')}
            <NativeSelect
              value={scope}
              onChange={(e) => {
                invalidate()
                setScope(e.target.value)
              }}
            >
              {options.map((o) => (
                <option key={o.value} value={o.value}>
                  {scopeLabel(o.value, zones, t)}
                </option>
              ))}
            </NativeSelect>
          </label>
        </div>
      )}
      <div
        role="group"
        aria-label={t('grants.presets')}
        className="flex flex-wrap gap-1.5"
      >
        {PRESETS.map((p) => (
          <button
            key={p.id}
            type="button"
            aria-pressed={sameAsPreset(p.id)}
            className={chipClass(sameAsPreset(p.id))}
            onClick={() => applyPreset(p.id)}
          >
            {t(`grants.preset.${p.id}`)}
          </button>
        ))}
      </div>
      {grouped.map(({ tier, items }) => (
        <fieldset
          key={tier}
          className={cn(
            'grid gap-1 rounded-lg p-2',
            tier === 'write:sensitive' ? 'mt-1 bg-muted' : 'bg-transparent',
          )}
        >
          <legend className="px-1 text-xs font-medium text-muted-foreground">
            {t(`grants.tier.${TIER_KEY[tier]}`, { defaultValue: tier })}
          </legend>
          {items.map((a) => {
            const label = t(`grants.action.${flatKey(a.name)}`, {
              defaultValue: a.name,
            })
            return (
              <label
                key={a.name}
                className="flex min-h-8 items-center gap-2 text-sm"
              >
                <Checkbox
                  aria-label={label}
                  checked={picked.includes(a.name)}
                  onCheckedChange={(on) => toggle(a.name, on)}
                />
                {label}
              </label>
            )
          })}
        </fieldset>
      ))}
      <div
        role="group"
        aria-label={t('grants.expiry.label')}
        className="flex flex-wrap items-center gap-1.5"
      >
        <span className="text-xs text-muted-foreground">
          {t('grants.expiry.label')}
        </span>
        {editing ? (
          <button
            type="button"
            aria-pressed={expiry === 'keep'}
            className={chipClass(expiry === 'keep')}
            onClick={() => setExpiry('keep')}
          >
            {t('grants.expiry.keep')}
          </button>
        ) : null}
        {EXPIRY_CHOICES.map((c) => (
          <button
            key={c}
            type="button"
            aria-pressed={expiry === c}
            className={chipClass(expiry === c)}
            onClick={() => {
              invalidate()
              setExpiry(c)
            }}
          >
            {c === 'never'
              ? t('grants.expiry.never')
              : t('grants.expiry.days', { count: c })}
          </button>
        ))}
      </div>
      {plan ? (
        <section
          aria-label={t('grants.planTitle')}
          className="grid gap-1.5 rounded-lg bg-muted p-3 text-xs"
        >
          <h3 className="font-medium">{t('grants.planTitle')}</h3>
          <p className="text-muted-foreground">{t('grants.planBody')}</p>
          <div className="flex flex-wrap gap-1.5">
            <ScopeChip scope={plan.plan.create.scope ?? scope} zones={zones} />
            {(plan.plan.create.actions ?? picked).map((n) => (
              <ActionChip key={n} name={n} tier={tierOf(n)} />
            ))}
          </div>
        </section>
      ) : null}
      {error ? (
        <div role="alert" className="grid gap-1 text-sm text-destructive">
          <p>{error}</p>
          {exists && !editing ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              className="w-fit"
              onClick={() => onOpenExisting(effectiveTeam, scope)}
            >
              {t('grants.openExisting')}
            </Button>
          ) : null}
        </div>
      ) : null}
    </>
  )
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-lg">
        <SheetHeader>
          <SheetTitle>
            {editing ? t('grants.editTitle') : t('grants.addTitle')}
          </SheetTitle>
          <SheetDescription>
            {editing
              ? t('grants.editBody', { team: grant.team_name })
              : t('grants.addBody')}
          </SheetDescription>
        </SheetHeader>
        <div className="grid gap-3 px-4 pb-4">{body}</div>
        <SheetFooter className="flex-row justify-end">
          <Button type="button" variant="ghost" onClick={onClose}>
            {t('grants.cancel')}
          </Button>
          {editing || plan ? (
            <Button
              type="button"
              disabled={
                picked.length === 0 || create.isPending || update.isPending
              }
              onClick={confirm}
            >
              {editing ? t('grants.save') : t('grants.apply')}
            </Button>
          ) : (
            <Button type="button" disabled={!canPreview} onClick={preview}>
              {t('grants.preview')}
            </Button>
          )}
        </SheetFooter>
        {stepUp.dialog}
      </SheetContent>
    </Sheet>
  )
}

// ref: c9a7caf70488
