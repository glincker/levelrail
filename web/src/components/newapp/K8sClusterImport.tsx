import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  useClusterNamespaces,
  useClusters,
  useClusterWorkloads,
} from '../../queries/clusters'
import { useImportK8sCluster } from '../../queries/importK8s'
import { Created, Report } from './K8sYamlImport'

interface PickerProps {
  label: string
  value: string
  options: string[]
  onChange: (v: string) => void
}

function Picker({ label, value, options, onChange }: PickerProps) {
  return (
    <div className="grid gap-1 text-sm">
      <span>{label}</span>
      <Select
        value={value}
        onValueChange={(v) => {
          if (v !== null) onChange(v)
        }}
      >
        <SelectTrigger aria-label={label}>
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {options.map((o) => (
            <SelectItem key={o} value={o}>
              {o}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </div>
  )
}

/** Picks Deployments from a connected cluster and turns them into apps, after a preview. */
export function K8sClusterImport() {
  const { data } = useClusters()
  const clusters = (data ?? []).map((c) => c.name)
  if (clusters.length === 0) return null
  return <ClusterForm clusters={clusters} />
}

function ClusterForm({ clusters }: { clusters: string[] }) {
  const { t } = useTranslation('newApp')
  const [cluster, setCluster] = useState('')
  const [namespace, setNamespace] = useState('')
  const [picked, setPicked] = useState<string[]>([])
  const [force, setForce] = useState(false)
  const namespaces = useClusterNamespaces(cluster, cluster !== '')
  const preview = useImportK8sCluster()
  const create = useImportK8sCluster()

  // Any change drops the preview, so Create only ever sends what was shown.
  const reset = () => {
    setForce(false)
    preview.reset()
    create.reset()
  }
  const plan = preview.data
  const done = create.data?.applied ? create.data : null
  const refused = create.data && !create.data.applied ? create.data : null
  const busy = preview.isPending || create.isPending
  const blockers = plan?.blockers ?? 0
  const error = namespaces.error ?? preview.error ?? create.error
  const request = { cluster, namespace, deployments: picked }

  return (
    <div className="grid gap-2 border-t border-border pt-3">
      <p className="text-sm font-medium">{t('k8sImport.clusterTitle')}</p>
      <div className="grid gap-2 sm:grid-cols-2">
        <Picker
          label={t('k8sImport.cluster')}
          value={cluster}
          options={clusters}
          onChange={(v) => {
            setCluster(v)
            setNamespace('')
            setPicked([])
            reset()
          }}
        />
        {cluster === '' ? null : (
          <Picker
            label={t('k8sImport.namespace')}
            value={namespace}
            options={(namespaces.data ?? []).map((n) => n.name)}
            onChange={(v) => {
              setNamespace(v)
              setPicked([])
              reset()
            }}
          />
        )}
      </div>
      {namespace === '' ? null : (
        <Workloads
          cluster={cluster}
          namespace={namespace}
          picked={picked}
          onPick={(next) => {
            setPicked(next)
            reset()
          }}
        />
      )}
      {done ? <Created report={done} /> : null}
      {!done && plan ? <Report report={refused ?? plan} /> : null}
      {error ? (
        <p role="alert" className="text-sm break-words text-destructive">
          {error.message}
        </p>
      ) : null}
      {!done && blockers > 0 ? (
        <label className="flex items-start gap-2 text-sm">
          <Checkbox
            checked={force}
            disabled={busy}
            onCheckedChange={(on) => setForce(on === true)}
          />
          {t('k8sImport.force', { n: blockers })}
        </label>
      ) : null}
      {done || picked.length === 0 ? null : (
        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            size="sm"
            variant={plan ? 'outline' : 'default'}
            disabled={busy}
            onClick={() => {
              create.reset()
              preview.mutate({ ...request, dryRun: true })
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
              onClick={() =>
                create.mutate({ ...request, dryRun: false, force })
              }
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

interface WorkloadsProps {
  cluster: string
  namespace: string
  picked: string[]
  onPick: (next: string[]) => void
}

function Workloads({ cluster, namespace, picked, onPick }: WorkloadsProps) {
  const { t } = useTranslation('newApp')
  const q = useClusterWorkloads(cluster, namespace)
  const rows = q.data?.pages.flatMap((p) => p.workloads) ?? []
  if (q.error) {
    return (
      <p role="alert" className="text-sm break-words text-destructive">
        {q.error.message}
      </p>
    )
  }
  if (!q.isPending && rows.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">
        {t('k8sImport.clusterEmpty')}
      </p>
    )
  }
  return (
    <div className="grid gap-1">
      <ul
        aria-label={t('k8sImport.deployments')}
        className="max-h-56 divide-y divide-border overflow-auto rounded-md border border-border"
      >
        {rows.map((w) => (
          <li key={w.name} className="px-3 py-1.5">
            <label className="flex flex-wrap items-center gap-2 text-sm">
              <Checkbox
                checked={picked.includes(w.name)}
                onCheckedChange={(on) =>
                  onPick(
                    on === true
                      ? [...picked, w.name]
                      : picked.filter((n) => n !== w.name),
                  )
                }
              />
              <span className="font-medium">{w.name}</span>
              <span className="min-w-0 font-mono text-xs break-all text-muted-foreground">
                {w.image}
              </span>
            </label>
          </li>
        ))}
      </ul>
      {q.hasNextPage ? (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          disabled={q.isFetchingNextPage}
          onClick={() => void q.fetchNextPage()}
        >
          {t('k8sImport.clusterMore')}
        </Button>
      ) : null}
    </div>
  )
}

// ref: cb72adb75d96
