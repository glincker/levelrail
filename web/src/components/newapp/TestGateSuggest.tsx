import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { useApplyTestGate, useTestGate } from '../../queries/testGate'

// Offers to run the repository's own tests before a deploy goes out.
export default function TestGateSuggest({ appName }: { appName: string }) {
  const { t } = useTranslation('gitSource')
  const [open, setOpen] = useState(false)
  const gate = useTestGate(appName, open)
  const apply = useApplyTestGate(appName)
  const d = gate.data
  const run = (mode: 'store' | 'pull_request' | 'gate') => {
    apply.mutate({
      mode,
      gate: mode !== 'pull_request' && !!d?.gate_available,
      digest: d?.digest ?? '',
    })
  }

  if (!open) {
    return (
      <Button
        variant="outline"
        size="sm"
        className="self-start"
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('testGate.action')}
      </Button>
    )
  }
  return (
    <div className="flex flex-col gap-3 rounded-lg border p-3 text-sm">
      {gate.isPending ? <p role="status">{t('testGate.checking')}</p> : null}
      {gate.isError ? (
        <p role="alert" className="text-tone-warning">
          {gate.error.message}
        </p>
      ) : null}
      {d?.deploys_gated && d.pipeline_exists ? (
        <p>{t('testGate.gated')}</p>
      ) : null}
      {d && !d.detected ? <p>{d.reason}</p> : null}
      {d?.detected ? (
        <>
          <p>{t('testGate.found', { file: d.plan?.evidence })}</p>
          <pre className="max-h-64 overflow-auto rounded-md bg-muted p-2 font-mono text-xs">
            {d.yaml}
          </pre>
        </>
      ) : null}
      {d && !d.gate_available && d.gate_reason ? (
        <p className="text-muted-foreground">{d.gate_reason}</p>
      ) : null}
      {d?.detected && !d.pipeline_exists ? (
        <div className="flex flex-wrap gap-2">
          <Button
            size="sm"
            disabled={apply.isPending}
            onClick={() => {
              run('store')
            }}
          >
            {d.gate_available
              ? t('testGate.storeAndGate')
              : t('testGate.store')}
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={apply.isPending}
            onClick={() => {
              run('pull_request')
            }}
          >
            {t('testGate.pullRequest')}
          </Button>
        </div>
      ) : null}
      {d?.pipeline_exists && !d.deploys_gated && d.gate_available ? (
        <Button
          size="sm"
          className="self-start"
          disabled={apply.isPending}
          onClick={() => {
            run('gate')
          }}
        >
          {t('testGate.gate')}
        </Button>
      ) : null}
      {d?.pull_request ? (
        <a
          className="underline"
          href={d.pull_request.url}
          target="_blank"
          rel="noreferrer"
        >
          {t('testGate.opened', { number: d.pull_request.number })}
        </a>
      ) : null}
      {apply.isError ? (
        <p role="alert" className="text-tone-warning">
          {apply.error.message}
        </p>
      ) : null}
    </div>
  )
}

// ref: bf839f3d3117
