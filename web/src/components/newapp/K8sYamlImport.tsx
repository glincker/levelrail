import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Textarea } from '@/components/ui/textarea'
import {
  useImportK8s,
  type K8sImportResponse,
  type K8sSeverity,
} from '../../queries/importK8s'
import { useTextFilePick } from '../../hooks/useTextFilePick'

const SEVERITY_STYLE: Record<K8sSeverity, string> = {
  blocker: 'text-destructive',
  'changes-behavior': 'text-tone-warning',
  'ignored-safe': 'text-muted-foreground',
}

export function Report({ report }: { report: K8sImportResponse }) {
  const { t } = useTranslation('newApp')
  const apps = report.apps ?? []
  return (
    <div className="grid gap-2 text-sm">
      {apps.length === 0 ? (
        <p>{t('k8sImport.noApps')}</p>
      ) : (
        <ul
          aria-label={t('k8sImport.appsLabel')}
          className="divide-y divide-border rounded-md border border-border"
        >
          {apps.map((app) => (
            <li key={app.name} className="flex flex-wrap gap-x-3 px-3 py-1.5">
              <span className="font-medium">{app.name}</span>
              <span className="min-w-0 font-mono text-xs break-all text-muted-foreground">
                {app.image}
              </span>
              <span className="text-xs text-muted-foreground">
                {t('k8sImport.replicas', { n: app.replicas })}
                {app.port
                  ? `, ${t('k8sImport.port', { port: app.port })}`
                  : null}
                {app.domains?.length ? `, ${app.domains.join(', ')}` : null}
              </span>
            </li>
          ))}
        </ul>
      )}
      <Findings report={report} />
    </div>
  )
}

function Findings({ report }: { report: K8sImportResponse }) {
  const { t } = useTranslation('newApp')
  const findings = report.findings ?? []
  if (findings.length === 0) return null
  return (
    <ul
      aria-label={t('k8sImport.findingsLabel')}
      className="max-h-56 divide-y divide-border overflow-auto rounded-md border border-border"
    >
      {findings.map((f, i) => (
        <li key={`${f.kind}/${f.name}/${f.field}/${i}`} className="px-3 py-1.5">
          <span className={SEVERITY_STYLE[f.severity]}>
            {t(`k8sImport.severity.${f.severity}`)}
          </span>{' '}
          <span className="font-mono text-xs break-all">
            {f.kind} {f.name} {f.field}
          </span>
          <span className="block text-xs break-words text-muted-foreground">
            {f.reason}
          </span>
        </li>
      ))}
    </ul>
  )
}

export function Created({ report }: { report: K8sImportResponse }) {
  const { t } = useTranslation('newApp')
  const results = report.result?.results ?? []
  const failed = results.filter(
    (r) => r.status !== 'applied' && r.status !== 'noop',
  )
  const bad = new Set(failed.filter((r) => r.kind === 'App').map((r) => r.name))
  return (
    <div role="status" className="grid gap-2 text-sm">
      <p>{t(failed.length ? 'k8sImport.partial' : 'k8sImport.created')}</p>
      <ul className="flex flex-wrap gap-x-3 gap-y-1">
        {(report.apps ?? [])
          .filter((app) => !bad.has(app.name))
          .map((app) => (
            <li key={app.name}>
              <Link
                to="/apps/$name"
                params={{ name: app.name }}
                className="underline underline-offset-2"
              >
                {app.name}
              </Link>
            </li>
          ))}
      </ul>
      {failed.map((r) => (
        <p
          key={`${r.kind}/${r.name}`}
          role="alert"
          className="break-words text-destructive"
        >
          {r.kind} {r.name}: {r.error ?? r.status}
        </p>
      ))}
      <Findings report={report} />
    </div>
  )
}

/** Turns pasted or dropped Kubernetes YAML into apps, after a preview. */
export function K8sYamlImport() {
  const { t } = useTranslation('newApp')
  const id = useId()
  const [manifest, setManifest] = useState('')
  const [force, setForce] = useState(false)
  const preview = useImportK8s()
  const create = useImportK8s()
  const picker = useTextFilePick()
  const plan = preview.data
  const done = create.data?.applied ? create.data : null
  const refused = create.data && !create.data.applied ? create.data : null
  const busy = preview.isPending || create.isPending
  const blockers = plan?.blockers ?? 0
  const error = create.error ?? preview.error

  // Any edit drops the preview, so Create only ever sends what was shown.
  const edit = (text: string) => {
    setManifest(text)
    setForce(false)
    preview.reset()
    create.reset()
  }
  const load = (file: File | undefined) => {
    void picker.read(file).then((text) => {
      if (text !== null) edit(text)
    })
  }

  return (
    <div className="grid gap-2">
      <label htmlFor={id} className="text-sm">
        {t('k8sImport.label')}
      </label>
      <Textarea
        id={id}
        value={manifest}
        rows={8}
        spellCheck={false}
        disabled={busy}
        className="font-mono text-xs"
        onChange={(e) => {
          edit(e.target.value)
        }}
        onDragOver={(e) => {
          e.preventDefault()
        }}
        onDrop={(e) => {
          const file = e.dataTransfer.files[0]
          if (!file) return
          e.preventDefault()
          load(file)
        }}
      />
      <label className="grid gap-1 text-xs text-muted-foreground">
        {t('k8sImport.file')}
        <input
          type="file"
          accept=".yaml,.yml,.json"
          disabled={busy}
          onChange={(e) => {
            load(e.target.files?.[0])
            e.target.value = ''
          }}
        />
      </label>
      {picker.error ? (
        <p role="alert" className="text-sm text-destructive">
          {picker.error}
        </p>
      ) : null}
      {done ? <Created report={done} /> : null}
      {!done && plan ? <Report report={refused ?? plan} /> : null}
      {refused?.issues?.map((issue) => (
        <p
          key={`${issue.line}/${issue.message}`}
          role="alert"
          className="text-sm text-destructive"
        >
          {issue.message}
        </p>
      ))}
      {error ? (
        <p role="alert" className="text-sm break-words text-destructive">
          {error.message}
        </p>
      ) : null}
      {!done && plan && blockers > 0 ? (
        <label className="flex items-start gap-2 text-sm">
          <Checkbox
            checked={force}
            disabled={busy}
            onCheckedChange={(on) => {
              setForce(on)
            }}
          />
          {t('k8sImport.force', { n: blockers })}
        </label>
      ) : null}
      {done ? null : (
        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            size="sm"
            variant={plan ? 'outline' : 'default'}
            disabled={busy || !manifest.trim()}
            onClick={() => {
              create.reset()
              preview.mutate({ manifest, dryRun: true })
            }}
          >
            {preview.isPending
              ? t('k8sImport.checking')
              : t('k8sImport.preview')}
          </Button>
          {plan ? (
            <Button
              type="button"
              size="sm"
              disabled={busy || !plan.apps?.length || (blockers > 0 && !force)}
              onClick={() => {
                create.mutate({ manifest, dryRun: false, force })
              }}
            >
              {create.isPending
                ? t('k8sImport.creating')
                : t('k8sImport.create', { n: plan.apps?.length ?? 0 })}
            </Button>
          ) : null}
        </div>
      )}
    </div>
  )
}

// ref: dff0563246e1
