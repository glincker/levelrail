import { isHeld } from '../../lib/heldAction'
import { PendingApprovalNotice } from '../PendingApprovalNotice'
import { Link } from '@tanstack/react-router'
import { RocketGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { useAppListOptional } from '../../queries/apps'
import { useInstallTemplate } from '../../queries/composeStack'

// Small, no required settings, passes the catalog smoke run on amd64 and arm64.
export const SAMPLE_TEMPLATE_ID = 'bentopdf'

/** One-click sample app from the template catalog, using the template's own defaults. */
export function SampleTemplateCard({
  embedded = false,
}: {
  // Inside a shared card the outer border comes from the parent.
  embedded?: boolean
}) {
  const t = useUntypedNamespaceT('getStarted')
  const { data: apps } = useAppListOptional()
  const install = useInstallTemplate(SAMPLE_TEMPLATE_ID)
  // Template installs get a generated app name, so match on the template id.
  const sample = Array.isArray(apps)
    ? apps.find((a) => a.template_id === SAMPLE_TEMPLATE_ID)
    : undefined
  const exists = install.isSuccess || sample !== undefined

  return (
    <section
      aria-labelledby="sample-template"
      className={
        embedded
          ? 'space-y-2 px-4 py-3'
          : 'space-y-2 rounded-lg border border-border bg-card px-4 py-3'
      }
    >
      <div className="flex flex-wrap items-center gap-3">
        <RocketGlassIcon aria-hidden="true" className="size-6 text-primary" />
        <div className="min-w-0 flex-1">
          <h2 id="sample-template" className="text-sm font-semibold">
            {t('sampleTemplate.title')}
          </h2>
          <p className="text-xs text-muted-foreground">
            {install.isSuccess
              ? t('sampleTemplate.started')
              : t('sampleTemplate.description')}
          </p>
        </div>
        {exists ? (
          <Button
            size="sm"
            variant="outline"
            render={
              sample ? (
                <Link to="/apps/$name" params={{ name: sample.name }} />
              ) : (
                <Link to="/apps" />
              )
            }
            nativeButton={false}
          >
            {t('sampleTemplate.open')}
          </Button>
        ) : (
          <>
            <Button
              size="sm"
              variant="outline"
              disabled={install.isPending}
              onClick={() => {
                install.mutate({})
              }}
            >
              {install.isPending
                ? t('sampleTemplate.creating')
                : t('sampleTemplate.cta')}
            </Button>
            <Link
              to="/templates"
              className="text-xs text-foreground underline underline-offset-4 focus-visible:outline-2 focus-visible:outline-ring"
            >
              {t('sampleTemplate.pick')}
            </Link>
          </>
        )}
      </div>
      {isHeld(install.error) ? (
        <PendingApprovalNotice />
      ) : install.isError ? (
        <Alert variant="destructive">
          <AlertDescription>
            {t('sampleTemplate.error', { message: install.error.message })}
          </AlertDescription>
        </Alert>
      ) : null}
    </section>
  )
}

// ref: 7f52610891db
