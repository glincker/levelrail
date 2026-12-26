import { useTranslation } from 'react-i18next'
import { SERVER_SECTIONS, serverSectionId } from './serverSections'

/** ServerSectionLinks jumps down the long server page. */
export function ServerSectionLinks() {
  const { t } = useTranslation('nodeCapacity')
  return (
    <nav aria-label={t('sections.label')} className="flex flex-wrap gap-1.5">
      {SERVER_SECTIONS.map((section) => (
        <a
          key={section}
          href={`#${serverSectionId(section)}`}
          className="rounded-md border border-border px-2.5 py-1 text-xs text-muted-foreground hover:bg-muted hover:text-foreground"
        >
          {t(`sections.${section}`)}
        </a>
      ))}
    </nav>
  )
}

// ref: 055f26eaea63
