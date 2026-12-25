import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useDeployGitSource } from '../../queries/gitSourceConnect'
import {
  useRepointGitSources,
  type GitHealthGroup,
  type RepointRequest,
  type RepointResult,
  type RepointRow,
} from '../../queries/gitSourceHealth'

function DeployButton({ app }: Readonly<{ app: string }>) {
  const { t } = useTranslation('gitRepos')
  const deploy = useDeployGitSource(app)
  return (
    <Button
      type="button"
      size="sm"
      variant="outline"
      disabled={deploy.isPending || deploy.isSuccess}
      onClick={() => deploy.mutate(undefined)}
    >
      {deploy.isSuccess ? t('repair.deployStarted') : t('repair.deploy')}
    </Button>
  )
}

function PlanRow({
  row,
  confirmed,
  onConfirm,
}: Readonly<{
  row: RepointRow
  confirmed: boolean
  onConfirm: (value: boolean) => void
}>) {
  const { t } = useTranslation('gitRepos')
  return (
    <li className="space-y-1 rounded-lg border border-foreground/10 p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="font-medium">{row.app}</span>
        {row.status === 'repointed' ? <DeployButton app={row.app} /> : null}
      </div>
      <TruncatedText
        className="block truncate text-xs text-muted-foreground"
        text={`${t('repair.old')}: ${row.old_repo_url} (${row.old_branch})`}
      />
      <TruncatedText
        className="block truncate text-xs"
        text={`${t('repair.new')}: ${row.new_repo_url} (${row.new_branch})`}
      />
      {row.credential ? (
        <p className="text-xs text-muted-foreground">
          {t(`repair.credential.${row.credential}`)}
        </p>
      ) : null}
      {row.blocked ? (
        <p className="text-xs text-tone-danger">
          {t(`repair.blocked.${row.blocked}`, {
            branch: row.default_branch ?? '',
          })}
        </p>
      ) : (
        <p className="text-xs text-muted-foreground">
          {t(`repair.commit.${row.commit_state}`)}
        </p>
      )}
      {row.status ? (
        <p role="status" className="text-xs font-medium">
          {t(`repair.status.${row.status}`)}
          {row.webhook === 'failed' ? ` ${t('repair.webhookFailed')}` : ''}
        </p>
      ) : null}
      {!row.status && !row.blocked && row.needs_confirm ? (
        <label className="flex items-center gap-2 text-xs">
          <Checkbox checked={confirmed} onCheckedChange={onConfirm} />
          {t('repair.confirmUnproven')}
        </label>
      ) : null}
    </li>
  )
}

export function RepairSourcesDialog({
  group,
  onClose,
}: Readonly<{ group: GitHealthGroup; onClose: () => void }>) {
  const { t } = useTranslation('gitRepos')
  const repoint = useRepointGitSources()
  const [to, setTo] = useState(group.suggested_url ?? group.repo_url)
  const oldBranch = group.branch ?? group.apps[0]?.branch ?? ''
  const [branch, setBranch] = useState(group.suggested_branch ?? oldBranch)
  const [plan, setPlan] = useState<RepointResult | null>(null)
  const [confirmed, setConfirmed] = useState<string[]>([])

  function request(): RepointRequest {
    const next = branch.trim()
    return {
      from: group.repo_url,
      to: to.trim(),
      branch_map:
        next && next !== oldBranch ? { [oldBranch]: next } : undefined,
    }
  }

  function showPlan(e: FormEvent) {
    e.preventDefault()
    setConfirmed([])
    repoint.mutate({ ...request(), dry_run: true }, { onSuccess: setPlan })
  }

  function apply() {
    if (!plan) return
    repoint.mutate(
      {
        ...request(),
        plan_hash: plan.plan_hash,
        confirm_unproven: confirmed,
      },
      // A refused apply means the plan moved on, so it must be read again.
      { onSuccess: setPlan, onError: () => setPlan(null) },
    )
  }

  const rows = plan?.rows ?? []
  const applied = plan !== null && !plan.dry_run
  const movable = rows.filter(
    (r) => !r.blocked && (!r.needs_confirm || confirmed.includes(r.app)),
  ).length

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="lg"
      keepOpenOnOutsidePress
      title={t('repair.title', { repo: group.repo })}
      subtitle={t('repair.subtitle')}
    >
      <form onSubmit={showPlan} className="space-y-3">
        <div className="space-y-1">
          <Label htmlFor="repair-to">{t('repair.newAddress')}</Label>
          <Input
            id="repair-to"
            value={to}
            disabled={applied}
            onChange={(e) => {
              setTo(e.target.value)
              setPlan(null)
            }}
          />
          {group.suggestion_source === 'same_name' ? (
            <p className="text-xs text-tone-warning">{t('repair.guess')}</p>
          ) : null}
        </div>
        <div className="space-y-1">
          <Label htmlFor="repair-branch">{t('repair.branch')}</Label>
          <Input
            id="repair-branch"
            value={branch}
            disabled={applied}
            onChange={(e) => {
              setBranch(e.target.value)
              setPlan(null)
            }}
          />
        </div>
        {repoint.isError ? (
          <p role="alert" className="text-sm text-tone-danger">
            {repoint.error.message}
          </p>
        ) : null}
        {plan ? (
          <ul className="space-y-2">
            {rows.map((row) => (
              <PlanRow
                key={row.app}
                row={row}
                confirmed={confirmed.includes(row.app)}
                onConfirm={(on) =>
                  setConfirmed((list) =>
                    on ? [...list, row.app] : list.filter((a) => a !== row.app),
                  )
                }
              />
            ))}
          </ul>
        ) : null}
        {plan && plan.hidden_apps > 0 ? (
          <p className="text-xs text-muted-foreground">
            {t('repair.hidden', { count: plan.hidden_apps })}
          </p>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {applied ? t('repair.done') : t('repair.cancel')}
          </Button>
          {!plan ? (
            <Button type="submit" disabled={repoint.isPending || !to.trim()}>
              {t('repair.showPlan')}
            </Button>
          ) : null}
          {plan && !applied ? (
            <Button
              type="button"
              disabled={repoint.isPending || movable === 0}
              onClick={apply}
            >
              {t('repair.apply', { count: movable })}
            </Button>
          ) : null}
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 8b37d6453d23
