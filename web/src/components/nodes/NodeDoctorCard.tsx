import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { LoadError } from '@/components/LoadError'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { useNodeDoctor, type NodeDoctorCheck } from '../../queries/nodeInsight'
import { useNodeOnboarding } from '../../queries/nodeOnboarding'

const VARIANT: Record<
  NodeDoctorCheck['status'],
  'success' | 'warning' | 'destructive' | 'muted'
> = { pass: 'success', warn: 'warning', fail: 'destructive', unknown: 'muted' }

// Results stay folded until asked so a healthy node adds no noise.
export function NodeDoctorCard({ nodeId }: { nodeId: string }) {
  const { t } = useTranslation('nodes')
  const [open, setOpen] = useState(false)
  const { data, isPending, isError, error, refetch } = useNodeDoctor(
    nodeId,
    open,
  )
  const onboarding = useNodeOnboarding(nodeId).data
  const os = onboarding?.os
  const eol = onboarding?.checks.find(
    (c) => c.id === 'os_eol' && c.status === 'warn',
  )

  const count = (status: NodeDoctorCheck['status']) =>
    data?.checks.filter((c) => c.status === status).length ?? 0

  return (
    <Card id="node-doctor">
      <CardHeader>
        <CardTitle>{t('doctor.title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        {os ? (
          <p className="text-sm">
            {[os.name, os.kernel && t('doctor.kernel', { version: os.kernel })]
              .filter(Boolean)
              .join(', ')}
          </p>
        ) : null}
        {eol ? (
          <div
            role="alert"
            className="flex flex-wrap items-center gap-2 text-sm"
          >
            <Badge variant="warning">{t('doctor.status.warn')}</Badge>
            <span>{eol.detail}</span>
            <span className="text-muted-foreground">{eol.fix}</span>
          </div>
        ) : null}
        <Collapsible open={open} onOpenChange={setOpen}>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="text-sm text-muted-foreground">
              {data
                ? t('doctor.lastResult', {
                    pass: count('pass'),
                    warn: count('warn'),
                    fail: count('fail'),
                  })
                : t('doctor.notRun')}
            </p>
            <CollapsibleTrigger
              className="w-auto"
              render={<Button type="button" variant="outline" size="sm" />}
            >
              {open ? t('doctor.hide') : t('doctor.run')}
            </CollapsibleTrigger>
          </div>
          <CollapsiblePanel className="space-y-3 pt-3">
            {isPending ? (
              <p role="status" className="text-sm text-muted-foreground">
                {t('doctor.running')}
              </p>
            ) : isError ? (
              <LoadError
                title={t('doctor.unavailable')}
                error={error}
                onRetry={() => void refetch()}
              />
            ) : (
              <ul className="space-y-2">
                {data.checks.map((c) => (
                  <li key={c.id} className="space-y-1 text-sm">
                    <div className="flex flex-wrap items-center gap-2">
                      <Badge variant={VARIANT[c.status]}>
                        {t(`doctor.status.${c.status}`)}
                      </Badge>
                      <span className="font-medium">
                        {t(`doctor.checks.${c.id}`, { defaultValue: c.id })}
                      </span>
                      <span className="text-muted-foreground">{c.detail}</span>
                    </div>
                    {c.fix ? (
                      <p className="pl-1 text-xs text-muted-foreground">
                        {c.fix}
                        {c.fix_command ? (
                          <code className="ml-2 font-mono">
                            {c.fix_command}
                          </code>
                        ) : null}
                      </p>
                    ) : null}
                  </li>
                ))}
                {!data.reported ? (
                  <li className="text-xs text-muted-foreground">
                    {t('doctor.noReport')}
                  </li>
                ) : null}
              </ul>
            )}
          </CollapsiblePanel>
        </Collapsible>
      </CardContent>
    </Card>
  )
}
