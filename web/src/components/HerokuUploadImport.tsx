import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { useTextFilePick } from '../hooks/useTextFilePick'
import { useUntypedNamespaceT } from '../i18n/untypedNamespaceT'
import { useImportConfigPlan } from '../queries/importConfig'
import {
  useApplyIac,
  usePlanIac,
  type IacItemResult,
  type IacPlan,
} from '../queries/iac'
import { IacPlanView } from './IacPlanView'

const PROCFILE_EXAMPLE = 'web: npm start'
const FILE_NAMES = ['Procfile', 'app.json'] as const

const LINK_CLASS = 'text-primary underline-offset-4 hover:underline'

function ResultName({ item }: { item: IacItemResult }) {
  if (item.kind === 'App') {
    return (
      <Link
        to="/apps/$name"
        params={{ name: item.name }}
        className={LINK_CLASS}
      >
        {item.name}
      </Link>
    )
  }
  if (item.kind === 'Database') {
    return (
      <Link
        to="/databases/$name"
        params={{ name: item.name }}
        className={LINK_CLASS}
      >
        {item.name}
      </Link>
    )
  }
  return <span>{item.name}</span>
}

// Created resources get links; anything else keeps the server's reason.
function ApplyResults({ results }: { results: IacItemResult[] }) {
  if (results.length === 0) return null
  return (
    <ul className="space-y-1 text-sm break-words">
      {results.map((r) => {
        const ok = r.status === 'applied' || r.status === 'noop'
        return (
          <li key={`${r.kind}/${r.name}`}>
            <span className="text-muted-foreground">{r.kind}</span>{' '}
            {ok ? (
              <ResultName item={r} />
            ) : (
              <span className="text-destructive">
                {r.name}: {r.error ?? r.reason ?? r.status}
              </span>
            )}
          </li>
        )
      })}
    </ul>
  )
}

// Heroku without an API token: the two config files are translated on the
// server, shown as a dry run, and only then applied.
export function HerokuUploadImport({ onUseToken }: { onUseToken: () => void }) {
  const t = useUntypedNamespaceT('migration')
  const { t: tCommon } = useTranslation('common')
  const picker = useTextFilePick()
  const [ignored, setIgnored] = useState<string[]>([])
  const [procfile, setProcfile] = useState('')
  const [appJson, setAppJson] = useState('')
  const [stack, setStack] = useState('imported')
  const [imageRepo, setImageRepo] = useState('')
  const [plan, setPlan] = useState<IacPlan | null>(null)
  const translate = useImportConfigPlan()
  const dry = usePlanIac()
  const apply = useApplyIac()
  const files = translate.data?.files

  async function onFiles(list: FileList | null) {
    const all = Array.from(list ?? [])
    const wanted = all.filter((f) => FILE_NAMES.some((n) => n === f.name))
    setIgnored(all.filter((f) => !wanted.includes(f)).map((f) => f.name))
    for (const { name, text } of await picker.readMany(wanted)) {
      if (name === FILE_NAMES[0]) setProcfile(text)
      else setAppJson(text)
    }
  }

  function onPreview() {
    setPlan(null)
    apply.reset()
    const sent: Record<string, string> = {}
    if (procfile.trim()) sent[FILE_NAMES[0]] = procfile
    if (appJson.trim()) sent[FILE_NAMES[1]] = appJson
    translate.mutate(
      {
        files: sent,
        stack: stack.trim() || undefined,
        image_repo: imageRepo.trim() || undefined,
      },
      {
        onSuccess: (r) =>
          dry.mutate({ files: r.files }, { onSuccess: setPlan }),
      },
    )
  }

  const err = translate.error ?? dry.error ?? apply.error
  const blocked =
    translate.data?.findings.some((f) => f.severity === 'blocker') ?? false

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('herokuUpload.title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        <p className="text-sm text-muted-foreground">
          {t('herokuUpload.intro')}
        </p>
        <div className="space-y-1.5">
          <Label htmlFor="heroku-files">{t('herokuUpload.files')}</Label>
          <Input
            id="heroku-files"
            type="file"
            multiple
            onChange={(e) => void onFiles(e.target.files)}
          />
          {picker.error ? (
            <p role="alert" className="text-sm text-destructive">
              {picker.error}
            </p>
          ) : null}
          {ignored.length > 0 ? (
            <p role="status" className="text-sm text-muted-foreground">
              {tCommon('fileRead.ignored', { names: ignored.join(', ') })}
            </p>
          ) : null}
        </div>
        <div className="grid gap-3 sm:grid-cols-2">
          <div className="space-y-1.5">
            <Label htmlFor="heroku-procfile">{FILE_NAMES[0]}</Label>
            <Textarea
              id="heroku-procfile"
              rows={4}
              spellCheck={false}
              className="font-mono text-xs"
              placeholder={PROCFILE_EXAMPLE}
              value={procfile}
              onChange={(e) => setProcfile(e.target.value)}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="heroku-appjson">{FILE_NAMES[1]}</Label>
            <Textarea
              id="heroku-appjson"
              rows={4}
              spellCheck={false}
              className="font-mono text-xs"
              value={appJson}
              onChange={(e) => setAppJson(e.target.value)}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="heroku-stack">{t('herokuUpload.stack')}</Label>
            <Input
              id="heroku-stack"
              autoComplete="off"
              value={stack}
              onChange={(e) => setStack(e.target.value)}
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="heroku-image">{t('herokuUpload.imageRepo')}</Label>
            <Input
              id="heroku-image"
              autoComplete="off"
              placeholder="registry.example.com/app"
              value={imageRepo}
              onChange={(e) => setImageRepo(e.target.value)}
            />
          </div>
        </div>
        {err ? (
          <Banner variant="critical" title={t('herokuUpload.failed')}>
            {err.message}
          </Banner>
        ) : null}
        {translate.data ? (
          <section
            className="space-y-2"
            aria-label={t('herokuUpload.findings')}
          >
            <p className="text-sm">
              {t('herokuUpload.services', {
                list: translate.data.services.join(', '),
              })}
            </p>
            <ul className="space-y-1 text-sm text-muted-foreground">
              {translate.data.findings.map((f) => (
                <li key={`${f.code}-${f.subject ?? ''}`}>
                  {f.message}
                  {f.fix ? ` ${f.fix}` : ''}
                </li>
              ))}
            </ul>
          </section>
        ) : null}
        {plan ? (
          <section className="space-y-2" aria-label={t('herokuUpload.dryRun')}>
            <h4 className="text-sm font-medium">{t('herokuUpload.dryRun')}</h4>
            <IacPlanView plan={plan} />
          </section>
        ) : null}
        {apply.data ? (
          <>
            <Banner
              variant={apply.data.failed > 0 ? 'warning' : 'success'}
              title={t('herokuUpload.applied')}
            >
              {t('herokuUpload.appliedCounts', {
                applied: apply.data.applied,
                failed: apply.data.failed,
              })}
            </Banner>
            <ApplyResults results={apply.data.results ?? []} />
          </>
        ) : null}
        <div className="flex flex-wrap gap-2">
          <Button
            type="button"
            onClick={onPreview}
            disabled={
              (!procfile.trim() && !appJson.trim()) ||
              translate.isPending ||
              dry.isPending
            }
          >
            {translate.isPending || dry.isPending
              ? t('herokuUpload.reading')
              : t('herokuUpload.preview')}
          </Button>
          {plan && files ? (
            <Button
              type="button"
              variant="outline"
              disabled={blocked || apply.isPending || apply.isSuccess}
              onClick={() => apply.mutate({ files })}
            >
              {apply.isPending
                ? t('herokuUpload.applying')
                : t('herokuUpload.apply')}
            </Button>
          ) : null}
          <Button type="button" variant="ghost" onClick={onUseToken}>
            {t('herokuUpload.useToken')}
          </Button>
        </div>
      </CardContent>
    </Card>
  )
}

// ref: 34934519be89
