import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ExternalLinkGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { useAppLoginGate } from '../queries/appLoginGate'
import { useServiceTemplate } from '../queries/serviceTemplates'
import type { AppDetail } from '../types/appDetail'
import { useDomainUrl } from './overview/useAppUrl'
import { isLoginService } from './templates/templateAccess'
import {
  TemplateLoginGuide,
  type GuideApp,
} from './templates/TemplateLoginGuide'

type StepsApp = Pick<AppDetail, 'template_id'> & GuideApp

// The login guide already covers these steps.
const GUIDE_STEPS = ['open_admin', 'create_login', 'change_default_login']

function dismissKey(name: string): string {
  return `lr.afterInstall.dismissed.${name}`
}

function readDismissed(name: string): boolean {
  try {
    return localStorage.getItem(dismissKey(name)) === '1'
  } catch {
    return false
  }
}

// One card after an install: how to get in, whether the app is still closed, mail, and what is left to do.
// Renders nothing for apps from templates that record neither.
export function AfterInstallSteps({ app }: { app: StepsApp }) {
  const { t } = useTranslation('nextSteps')
  const [dismissed, setDismissed] = useState(() => readDismissed(app.name))
  const template = useServiceTemplate(app.template_id ?? '')
  const toUrl = useDomainUrl()
  const guided = isLoginService(app.name, template.data?.access)
  const gate = useAppLoginGate(app.name, guided)
  const held = guided && gate.data?.setup_hold === true
  const recorded = template.data?.next_steps ?? []
  const steps = guided
    ? recorded.filter((step) => !GUIDE_STEPS.includes(step.key))
    : recorded
  // A closed app keeps its card, so the button that opens it cannot get lost.
  if ((dismissed && !held) || (steps.length === 0 && !guided)) return null

  const host = app.domains?.[0]
  const dismiss = () => {
    try {
      localStorage.setItem(dismissKey(app.name), '1')
    } catch {
      // Storage can be blocked; the banner just returns next load.
    }
    setDismissed(true)
  }

  return (
    <div className="rounded-lg border border-border bg-card p-3">
      <div className="flex items-start justify-between gap-2">
        <p className="text-sm font-medium">{t('title', { name: app.name })}</p>
        {held ? null : (
          <Button
            type="button"
            size="sm"
            variant="ghost"
            aria-label={t('dismiss')}
            onClick={dismiss}
          >
            <XGlassIcon className="size-5" aria-hidden="true" />
          </Button>
        )}
      </div>
      {guided && template.data ? (
        <div className="mt-2">
          <TemplateLoginGuide app={app} template={template.data} />
        </div>
      ) : null}
      {steps.length > 0 ? (
        <ol className="mt-2 list-decimal space-y-1 pl-5 text-sm text-foreground/80">
          {steps.map((step) => (
            <li key={step.key}>
              {step.key === 'open_admin' && host && step.path ? (
                <a
                  href={`${toUrl(host)}${step.path}`}
                  target="_blank"
                  rel="noreferrer noopener"
                  className="inline-flex items-center gap-1 text-primary underline underline-offset-4"
                >
                  {t(`steps.${step.key}`)}
                  <ExternalLinkGlassIcon
                    className="size-4"
                    aria-hidden="true"
                  />
                </a>
              ) : step.key === 'point_domain' ? (
                <Link
                  to="/apps/$name/domains"
                  params={{ name: app.name }}
                  className="text-primary underline underline-offset-4"
                >
                  {t(`steps.${step.key}`)}
                </Link>
              ) : (
                t(`steps.${step.key}`)
              )}
            </li>
          ))}
        </ol>
      ) : null}
    </div>
  )
}
