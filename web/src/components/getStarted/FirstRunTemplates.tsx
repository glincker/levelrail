import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { useServiceTemplates } from '../../queries/serviceTemplates'
import { TemplateLogoTile } from '../TemplateLogoTile'

const DEFAULT_SHOWN = 6
const SHOWN = Number(import.meta.env.VITE_TEMPLATE_SUGGESTIONS) || DEFAULT_SHOWN

const CHIP =
  'inline-flex min-h-11 items-center gap-2 rounded-lg border border-border bg-card px-2.5 py-1.5 text-sm text-foreground hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring/50 focus-visible:outline-none sm:min-h-0'

/** Proven templates that deploy without any setup, one tap from their preview page. */
export default function FirstRunTemplates() {
  const { t } = useTranslation('getStarted')
  const { data } = useServiceTemplates()
  const picks = (Array.isArray(data) ? data : [])
    .filter((tpl) => tpl.verified && !tpl.requires_configuration)
    .sort((a, b) => Number(!!b.proven_on) - Number(!!a.proven_on))
    .slice(0, SHOWN)
  if (picks.length === 0) return null

  return (
    <nav aria-label={t('first.popular.title')} className="space-y-2">
      <p className="text-xs font-medium text-muted-foreground">
        {t('first.popular.title')}
      </p>
      <ul className="flex flex-wrap gap-2">
        {picks.map((tpl) => (
          <li key={tpl.id}>
            <Link to="/templates/$id" params={{ id: tpl.id }} className={CHIP}>
              <TemplateLogoTile id={tpl.id} name={tpl.name} />
              {tpl.name}
            </Link>
          </li>
        ))}
        <li>
          <Link to="/templates" className={CHIP}>
            {t('first.popular.all')}
          </Link>
        </li>
      </ul>
    </nav>
  )
}
