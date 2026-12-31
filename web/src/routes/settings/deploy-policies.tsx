import { EmptyState } from '@/components/ui/empty-state'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { createFileRoute } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon, InboxGlassIcon } from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Field, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { VacationFreezeCard } from '../../components/settings/VacationFreezeCard'
import { PolicyCheckResults } from '../../components/policy/PolicyCheckResults'
import { TrustedSigners } from '../../components/policy/TrustedSigners'
import { ComplianceList } from '../../components/policy/ComplianceList'
import { PresetPicker } from '../../components/policy/PresetPicker'
import { PolicyRuleEditor } from '../../components/policy/PolicyRuleEditor'
import {
  inputsFromRules,
  rulesFromInputs,
  type RuleInputs,
} from '../../components/policy/policyRules'
import { useRuntimeSettings } from '../../queries/runtimeSettings'
import { projectListQueryOptions } from '../../queries/projects'
import { globalEnvironmentsQueryOptions } from '../../queries/globalEnvironments'
import { useIsRoot } from '../../hooks/useIsRoot'
import { ApiError } from '../../lib/apiError'
import { LoadError } from '../../components/LoadError'
import {
  POLICY_RULE_IDS,
  deployPoliciesQueryOptions,
  useCheckDeployPolicy,
  useClearDeployPolicy,
  useSaveDeployPolicy,
  type DeployPolicy,
  type PolicyMode,
  type PolicyRuleId,
  type PolicyRules,
  type PolicyScope,
} from '../../queries/deployPolicies'

export const Route = createFileRoute('/settings/deploy-policies')({
  component: DeployPoliciesPage,
})

const SCOPES: PolicyScope[] = ['org', 'project', 'environment']
const ORG_ID = 'org'

type Modes = Partial<Record<PolicyRuleId, PolicyMode>>

interface Draft {
  key: string
  modes: Modes
  inputs: RuleInputs
}

const HISTORY_DAYS = Number(import.meta.env.VITE_POLICY_HISTORY_DAYS) || 30

function formFromRules(rules: PolicyRules) {
  const modes: Modes = {}
  for (const rid of POLICY_RULE_IDS) {
    const r = rules[rid]
    if (r) modes[rid] = r.mode
  }
  return { modes, inputs: inputsFromRules(rules) }
}

/** PUT replaces the whole set, so untouched rules are sent back exactly as stored. */
function keepUntouched(
  stored: PolicyRules,
  built: PolicyRules,
  modes: Modes,
  inputs: RuleInputs,
): PolicyRules {
  const before = formFromRules(stored)
  const out: PolicyRules = { ...stored }
  for (const rid of POLICY_RULE_IDS) {
    if (
      modes[rid] === before.modes[rid] &&
      inputs[rid] === before.inputs[rid]
    ) {
      continue
    }
    if (built[rid]) out[rid] = built[rid]
    else delete out[rid]
  }
  return out
}

function DeployPoliciesPage() {
  const { t } = useTranslation('deployPolicies')
  const isRoot = useIsRoot()
  const { data, isPending, error, refetch } = useQuery(
    deployPoliciesQueryOptions(),
  )
  const save = useSaveDeployPolicy()
  const signerSetting = useRuntimeSettings(['policy.image_trusted_signers'])
  const signerValue = signerSetting.data?.settings[0]?.value
  const signerCount = Array.isArray(signerValue) ? signerValue.length : null
  const clear = useClearDeployPolicy()
  const check = useCheckDeployPolicy()
  const [scope, setScope] = useState<PolicyScope>('org')
  const [scopeId, setScopeId] = useState('')
  const [draft, setDraft] = useState<Draft | null>(null)
  const [formError, setFormError] = useState<string | null>(null)
  const [confirmClear, setConfirmClear] = useState(false)
  const notConfigured = error instanceof ApiError && error.status === 501
  const projects = useQuery(projectListQueryOptions()).data ?? []
  const environments = useQuery(globalEnvironmentsQueryOptions()).data ?? []
  const choices: Record<PolicyScope, { id: string; name: string }[]> = {
    org: [],
    project: projects,
    environment: environments.map((e) => {
      const project = projects.find((p) => p.id === e.project_id)
      return {
        id: e.id,
        name: project ? `${project.name} / ${e.name}` : e.name,
      }
    }),
  }
  const nameOf = (s: PolicyScope, sid: string) =>
    choices[s].find((c) => c.id === sid)?.name ?? sid
  const id = scope === 'org' ? ORG_ID : scopeId.trim()
  const key = `${scope}/${id}`
  const storedRules =
    data?.find((p) => p.scope === scope && p.scope_id === id)?.rules ?? {}
  const { modes, inputs } =
    draft?.key === key ? draft : formFromRules(storedRules)
  // Editing before the stored set is known would overwrite it on save.
  const ready = data !== undefined && id !== ''
  const scopeName =
    scope === 'org'
      ? t('scope.org')
      : `${t(`scope.${scope}`)}: ${nameOf(scope, id)}`

  function load(p: DeployPolicy) {
    setScope(p.scope)
    setScopeId(p.scope === 'org' ? '' : p.scope_id)
    setDraft(null)
    setFormError(null)
  }

  function build() {
    if (id === '') {
      setFormError(t('errors.idRequired'))
      return null
    }
    const built = rulesFromInputs(modes, inputs)
    if ('badRule' in built) {
      setFormError(
        t('errors.numberRequired', { rule: t(`rules.${built.badRule}.title`) }),
      )
      return null
    }
    setFormError(null)
    return keepUntouched(storedRules, built.rules, modes, inputs)
  }

  // What the editor shows now, for saying what a preset would replace.
  function currentRules(): PolicyRules {
    const built = rulesFromInputs(modes, inputs)
    return 'badRule' in built ? storedRules : built.rules
  }

  function onSave() {
    const rules = build()
    if (!rules) return
    save.mutate(
      { scope, id, rules },
      {
        onSuccess: () => toast.add({ type: 'success', title: t('saved') }),
        onError: (err) => toast.add({ type: 'error', title: err.message }),
      },
    )
  }

  // A preset only fills the draft; nothing is stored until the normal save.
  function onPreset(rules: PolicyRules) {
    setDraft({ key, ...formFromRules(rules) })
    setFormError(null)
    check.mutate({ scope, scope_id: id, rules, history_days: HISTORY_DAYS })
  }

  function onClear() {
    clear.mutate(
      { scope, id },
      {
        onSuccess: () => {
          setDraft({ key, modes: {}, inputs: {} })
          setConfirmClear(false)
          toast.add({ type: 'success', title: t('cleared') })
        },
        onError: (err) => toast.add({ type: 'error', title: err.message }),
      },
    )
  }

  function onDryRun() {
    const rules = build()
    if (!rules) return
    check.mutate({ scope, scope_id: id, rules, history_days: HISTORY_DAYS })
  }

  return (
    <PageTemplate
      icon={<ShieldCheckGlassIcon className="text-tone-success" size="1.4em" />}
      title={t('title')}
      description={t('description')}
    >
      {notConfigured ? (
        <Banner variant="critical" title={t('notConfigured')} />
      ) : null}
      {error && !notConfigured ? (
        <LoadError error={error} onRetry={() => void refetch()} />
      ) : null}
      {isRoot ? null : <Banner variant="info" title={t('rootOnly')} />}
      <ComplianceList isRoot={isRoot} />
      <VacationFreezeCard isRoot={isRoot} />
      <div className="grid gap-4 sm:grid-cols-2">
        <Field>
          <FieldLabel htmlFor="dp-scope">{t('scope.label')}</FieldLabel>
          <Select
            value={scope}
            onValueChange={(v) => {
              setScope(v as PolicyScope)
              setScopeId('')
              setDraft(null)
              setFormError(null)
            }}
          >
            <SelectTrigger id="dp-scope" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {SCOPES.map((s) => (
                <SelectItem key={s} value={s}>
                  {t(`scope.${s}`)}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        {scope === 'org' ? null : choices[scope].length > 0 ? (
          <Field data-invalid={formError ? true : undefined}>
            <FieldLabel htmlFor="dp-scope-id">{t(`scope.${scope}`)}</FieldLabel>
            <Select
              value={scopeId || null}
              onValueChange={(v) => {
                setScopeId(v ?? '')
                setFormError(null)
              }}
            >
              <SelectTrigger
                id="dp-scope-id"
                className="w-full"
                aria-invalid={!!formError}
              >
                <SelectValue placeholder={t('scope.pick')} />
              </SelectTrigger>
              <SelectContent>
                {choices[scope].map((c) => (
                  <SelectItem key={c.id} value={c.id}>
                    {c.name}
                  </SelectItem>
                ))}
                {scopeId && !choices[scope].some((c) => c.id === scopeId) ? (
                  <SelectItem value={scopeId}>{scopeId}</SelectItem>
                ) : null}
              </SelectContent>
            </Select>
          </Field>
        ) : (
          <Field data-invalid={formError ? true : undefined}>
            <FieldLabel htmlFor="dp-scope-id">{t('scope.idLabel')}</FieldLabel>
            <Input
              id="dp-scope-id"
              value={scopeId}
              placeholder={t('scope.idPlaceholder')}
              onChange={(e) => {
                setScopeId(e.target.value)
              }}
              aria-invalid={!!formError}
            />
          </Field>
        )}
      </div>
      <PresetPicker
        current={currentRules()}
        disabled={!isRoot || !ready}
        onApply={onPreset}
      />
      <PolicyRuleEditor
        modes={modes}
        inputs={inputs}
        disabled={!isRoot || !ready}
        signerCount={signerCount}
        onMode={(rid, m) => {
          setDraft({ key, modes: { ...modes, [rid]: m }, inputs })
        }}
        onInput={(rid, v) => {
          setDraft({ key, modes, inputs: { ...inputs, [rid]: v } })
        }}
      />
      <TrustedSigners disabled={!isRoot} />
      {formError ? <Banner variant="critical" title={formError} /> : null}
      <div className="flex flex-wrap items-center gap-2">
        <Button
          disabled={!isRoot || data === undefined || save.isPending}
          onClick={onSave}
        >
          {t('save')}
        </Button>
        <Button variant="outline" disabled={check.isPending} onClick={onDryRun}>
          {t('dryRun')}
        </Button>
        <Button
          variant="outline"
          disabled={!isRoot || clear.isPending}
          onClick={() => {
            if (id === '') {
              setFormError(t('errors.idRequired'))
              return
            }
            setConfirmClear(true)
          }}
        >
          {t('clear')}
        </Button>
        <span className="text-xs text-muted-foreground">{t('dryRunHint')}</span>
      </div>
      <ConfirmDialog
        open={confirmClear}
        onOpenChange={setConfirmClear}
        title={t('clearConfirm.title', { scope: scopeName })}
        description={t('clearConfirm.body')}
        confirmLabel={t('clear')}
        tone="destructive"
        pending={clear.isPending}
        onConfirm={onClear}
      />
      {check.error ? (
        <Banner variant="critical" title={check.error.message} />
      ) : null}
      {check.data ? <PolicyCheckResults result={check.data} /> : null}
      <section className="space-y-2">
        <h2 className="text-sm font-medium">{t('stored.title')}</h2>
        {!isPending && data?.length === 0 ? (
          <EmptyState
            compact
            icon={<InboxGlassIcon className="size-5" />}
            title={t('stored.empty')}
          />
        ) : null}
        {data?.map((p) => (
          <Card key={`${p.scope}/${p.scope_id}`}>
            <CardContent className="flex flex-wrap items-center justify-between gap-3">
              <div className="min-w-0">
                <p className="text-sm font-medium">
                  {t(`scope.${p.scope}`)}
                  {p.scope === 'org' ? '' : `: ${nameOf(p.scope, p.scope_id)}`}
                </p>
                <p className="text-xs text-muted-foreground">
                  {Object.keys(p.rules)
                    .map((rid) => t(`rules.${rid as PolicyRuleId}.title`))
                    .join(', ')}
                </p>
              </div>
              <Button
                variant="outline"
                size="sm"
                onClick={() => {
                  load(p)
                }}
              >
                {t('stored.edit')}
              </Button>
            </CardContent>
          </Card>
        ))}
      </section>
    </PageTemplate>
  )
}
