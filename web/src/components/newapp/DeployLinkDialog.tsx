import { useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CheckGlassIcon,
  CopyGlassIcon,
  GitBranchGlassIcon,
  RocketGlassIcon,
} from '@thesvg/ui-react'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { InfoTip } from '@/components/ui/info-tip'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { cn } from '@/lib/utils'
import { BrandTile } from '../BrandLogoBadge'
import { useCopyToClipboard } from '../../hooks/useCopyToClipboard'
import { useBrand } from '../../hooks/useBrand'
import {
  DEPLOY_BADGE_URL,
  buildRepoLinkUrl,
  repoLinkHtml,
  repoLinkMarkdown,
} from '../../lib/deployRepoLink'

type Format = 'markdown' | 'html' | 'link'

const PROVIDERS: [RegExp, string][] = [
  [/github\.com/i, 'github'],
  [/gitlab\./i, 'gitlab'],
  [/bitbucket\.org/i, 'bitbucket'],
  [/codeberg\.org/i, 'codeberg'],
]

function providerOf(repo: string): string | null {
  return PROVIDERS.find(([re]) => re.test(repo))?.[1] ?? null
}

/**
 * Shows a Deploy button link for this dashboard plus Markdown and HTML
 * snippets. With no `repo` it asks for one; the link only prefills.
 */
export function DeployLinkDialog({
  open,
  onOpenChange,
  repo = '',
  branch = '',
  name = '',
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  repo?: string
  branch?: string
  name?: string
}) {
  const { t } = useTranslation('newApp')
  const brand = useBrand()
  const [repoIn, setRepoIn] = useState(repo)
  const [branchIn, setBranchIn] = useState(branch)
  const [nameIn, setNameIn] = useState(name)
  const askRepo = repo === ''
  const built = useMemo(
    () =>
      buildRepoLinkUrl(window.location.origin, {
        repo: repoIn,
        branch: branchIn,
        name: nameIn,
      }),
    [repoIn, branchIn, nameIn],
  )
  const alt = t('deployLinkDialog.alt', { brand: brand.Name })
  const bad = (k: string) => built.invalid.includes(k)
  const [format, setFormat] = useState<Format>('markdown')
  const [badgeFailed, setBadgeFailed] = useState(false)
  const { copied, copy } = useCopyToClipboard()
  const provider = providerOf(repoIn)
  const repoOk = repoIn !== '' && !bad('repo')
  const output =
    built.url === null
      ? ''
      : format === 'markdown'
        ? repoLinkMarkdown(alt, built.url)
        : format === 'html'
          ? repoLinkHtml(alt, built.url)
          : built.url

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="max-w-xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-1.5">
            {t('deployLinkDialog.title')}
            <InfoTip label={t('deployLinkDialog.info')}>
              {t('deployLinkDialog.description')}
            </InfoTip>
          </DialogTitle>
          <DialogDescription>{t('deployLinkDialog.lead')}</DialogDescription>
        </DialogHeader>
        <div className="space-y-4">
          <div className="grid gap-3 sm:grid-cols-2">
            {askRepo ? (
              <Field className="sm:col-span-2">
                <FieldLabel htmlFor="dld-repo">
                  {t('deployLinkDialog.repo')}
                </FieldLabel>
                <div className="relative">
                  <span className="pointer-events-none absolute top-1/2 left-2 -translate-y-1/2">
                    {provider ? (
                      <BrandTile name={provider} label={provider} size="sm" />
                    ) : (
                      <GitBranchGlassIcon
                        className="size-5 text-muted-foreground"
                        aria-hidden="true"
                      />
                    )}
                  </span>
                  <Input
                    id="dld-repo"
                    className="pr-9 pl-10 font-mono"
                    placeholder="https://github.com/you/app"
                    spellCheck={false}
                    autoComplete="off"
                    aria-invalid={bad('repo') && repoIn !== ''}
                    value={repoIn}
                    onChange={(e) => {
                      setRepoIn(e.target.value)
                    }}
                  />
                  {repoOk ? (
                    <CheckGlassIcon
                      className="pointer-events-none absolute top-1/2 right-2.5 size-5 -translate-y-1/2 text-tone-success"
                      aria-hidden="true"
                    />
                  ) : null}
                </div>
                {bad('repo') && repoIn !== '' ? (
                  <FieldError>{t('deployLinkDialog.errors.repo')}</FieldError>
                ) : null}
              </Field>
            ) : null}
            <Field>
              <FieldLabel
                htmlFor="dld-branch"
                className="text-xs text-muted-foreground"
              >
                {t('deployLinkDialog.branch')}
              </FieldLabel>
              <Input
                id="dld-branch"
                className="h-8 font-mono text-sm"
                placeholder="main"
                value={branchIn}
                onChange={(e) => {
                  setBranchIn(e.target.value)
                }}
              />
              {bad('branch') ? (
                <FieldError>{t('deployLinkDialog.errors.branch')}</FieldError>
              ) : null}
            </Field>
            <Field>
              <FieldLabel
                htmlFor="dld-name"
                className="text-xs text-muted-foreground"
              >
                {t('deployLinkDialog.name')}
              </FieldLabel>
              <Input
                id="dld-name"
                className="h-8 text-sm"
                value={nameIn}
                onChange={(e) => {
                  setNameIn(e.target.value)
                }}
              />
              {bad('name') ? (
                <FieldError>{t('deployLinkDialog.errors.name')}</FieldError>
              ) : null}
            </Field>
          </div>

          <div className="glinr-lift space-y-3 p-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-xs font-medium text-muted-foreground">
                {t('deployLinkDialog.preview')}
              </span>
              <SegmentedControl
                aria-label={t('deployLinkDialog.format')}
                value={format}
                onValueChange={setFormat}
                options={[
                  { value: 'markdown', label: t('deployLinkDialog.markdown') },
                  { value: 'html', label: t('deployLinkDialog.html') },
                  { value: 'link', label: t('deployLinkDialog.url') },
                ]}
              />
            </div>
            <div
              className={cn(
                'flex min-h-14 items-center justify-center rounded-lg bg-muted/40 p-3',
                built.url === null && 'opacity-50',
              )}
            >
              {badgeFailed ? (
                <span className="inline-flex items-center gap-2 rounded-md bg-foreground px-3 py-2 text-sm font-semibold text-background">
                  <RocketGlassIcon className="size-5" aria-hidden="true" />
                  {alt}
                </span>
              ) : (
                <img
                  src={DEPLOY_BADGE_URL}
                  alt={alt}
                  className="h-10"
                  onError={() => {
                    setBadgeFailed(true)
                  }}
                />
              )}
            </div>
            <div className="flex items-stretch gap-2">
              <pre
                aria-label={t(`deployLinkDialog.${format}`)}
                className="min-w-0 flex-1 overflow-x-auto rounded-lg bg-muted p-2.5 font-mono text-xs break-all whitespace-pre-wrap text-foreground"
              >
                {output || t('deployLinkDialog.empty')}
              </pre>
              <Button
                type="button"
                size="sm"
                className="h-auto self-stretch"
                disabled={output === ''}
                onClick={() => {
                  copy(output)
                }}
              >
                {copied ? (
                  <CheckGlassIcon size="1.4em" aria-hidden />
                ) : (
                  <CopyGlassIcon size="1.4em" aria-hidden />
                )}
                {copied
                  ? t('deployLinkDialog.copied')
                  : t('deployLinkDialog.copy')}
              </Button>
            </div>
          </div>
        </div>
      </DialogContent>
    </Dialog>
  )
}
