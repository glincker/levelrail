import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  ArrowLeftGlassIcon,
  ArrowRightGlassIcon,
  PencilGlassIcon,
  ThumbsDownGlassIcon,
  ThumbsUpGlassIcon,
} from '@thesvg/ui-react'
import { useBrand } from '@/hooks/useBrand'
import { docsSourceUrl } from '@/lib/docsPathMapper'
import { cn } from '@/lib/utils'
import { docsNeighbours, type Neighbour } from '@/lib/docsPaths'
import type { DocsManifest } from '../types/docs'
import { ClipReveal } from '@/components/ui/ClipReveal'

function PagerLink({
  neighbour,
  dir,
}: {
  neighbour: Neighbour
  dir: 'prev' | 'next'
}) {
  const { t } = useTranslation('help')
  const splat = neighbour.route.replace(/^\//, '')
  const Arrow = dir === 'prev' ? ArrowLeftGlassIcon : ArrowRightGlassIcon
  return (
    <Link
      to={splat ? '/help/$' : '/help'}
      params={splat ? { _splat: splat } : undefined}
      className={cn(
        'flex min-w-0 flex-1 flex-col gap-0.5 rounded-md border border-border px-3 py-2 text-sm hover:bg-muted/50',
        dir === 'next' && 'items-end text-right',
      )}
    >
      <span className="text-xs text-muted-foreground">
        {dir === 'prev' ? t('pager.previous') : t('pager.next')}
      </span>
      <span className="flex max-w-full items-center gap-1 font-medium">
        {dir === 'prev' ? <Arrow className="size-4 shrink-0" /> : null}
        <span className="truncate">
          <ClipReveal text={neighbour.title} />
          {neighbour.title}
        </span>
        {dir === 'next' ? <Arrow className="size-4 shrink-0" /> : null}
      </span>
    </Link>
  )
}

export function DocsPageFooter({
  manifest,
  routePath,
  file,
}: {
  manifest: DocsManifest
  routePath: string
  file: string
}) {
  const { t } = useTranslation('help')
  const brand = useBrand()
  const [vote, setVote] = useState<'up' | 'down' | null>(null)
  const { prev, next } = docsNeighbours(manifest, routePath)
  const editHref = brand.RepoURL
    ? docsSourceUrl(brand.RepoURL, file, 'edit')
    : null
  const voteClass = (active: boolean) =>
    cn(
      'inline-flex items-center gap-1 rounded-md border border-border px-2 py-1 text-xs text-muted-foreground hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring',
      active && 'border-state-accent font-semibold text-foreground',
    )

  return (
    <footer className="mt-10 max-w-[72ch] space-y-4 border-t border-border pt-4">
      {prev || next ? (
        <nav aria-label={t('pager.label')} className="flex gap-3">
          {prev ? (
            <PagerLink neighbour={prev} dir="prev" />
          ) : (
            <span className="flex-1" />
          )}
          {next ? (
            <PagerLink neighbour={next} dir="next" />
          ) : (
            <span className="flex-1" />
          )}
        </nav>
      ) : null}
      <div className="flex flex-wrap items-center gap-x-3 gap-y-2 text-sm">
        <span className="text-muted-foreground" id="docs-helpful-label">
          {t('feedback.question')}
        </span>
        <div
          role="group"
          aria-labelledby="docs-helpful-label"
          className="flex gap-2"
        >
          <button
            type="button"
            aria-pressed={vote === 'up'}
            onClick={() => setVote('up')}
            className={voteClass(vote === 'up')}
          >
            <ThumbsUpGlassIcon className="size-4" />
            {t('feedback.yes')}
          </button>
          <button
            type="button"
            aria-pressed={vote === 'down'}
            onClick={() => setVote('down')}
            className={voteClass(vote === 'down')}
          >
            <ThumbsDownGlassIcon className="size-4" />
            {t('feedback.no')}
          </button>
        </div>
        <span role="status" className="text-xs text-muted-foreground">
          {vote ? t('feedback.thanks') : ''}
        </span>
        {editHref ? (
          <a
            href={editHref}
            target="_blank"
            rel="noreferrer"
            className="ml-auto inline-flex items-center gap-1 text-xs text-muted-foreground hover:text-foreground"
          >
            <PencilGlassIcon className="size-4" />
            {t('feedback.editOnGitHub')}
          </a>
        ) : null}
      </div>
    </footer>
  )
}

// ref: fd0e65b3c6ff
