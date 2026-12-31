import { activeClient } from './cliCommand'
// Provider catalogue for the CI deploy trust form and its copyable setup
// snippets. The job lines mirror docs/ci-examples so docs and dashboard agree.

export type CIProvider = 'github' | 'gitlab' | 'circleci'

export const CI_PROVIDERS: readonly CIProvider[] = [
  'github',
  'gitlab',
  'circleci',
]

export function ciProviderOf(value: string | undefined): CIProvider {
  return value === 'gitlab' || value === 'circleci' ? value : 'github'
}

export interface CIJobSnippet {
  language: 'bash' | 'yaml'
  code: string
}

const PLACEHOLDER_URL = 'https://dashboard.example.com'
const RELEASE = 'https://github.com/glincker/levelrail/releases/latest/download'
const IMAGE_NOTE =
  '# The image your build step pushed, ideally pinned by digest (name@sha256:...).'

// Verified installer download, the same lines docs/ci-examples uses.
const INSTALL = [
  `curl -fsSLO ${RELEASE}/install-cli.sh`,
  `curl -fsSLO ${RELEASE}/checksums.txt`,
  "grep ' install-cli.sh$' checksums.txt | sha256sum -c -",
  'sh install-cli.sh',
]

// jobSnippet is a whole deploy job: install, identify, deploy and wait. apiUrl
// is the control plane address the token is issued for.
export function jobSnippet(
  provider: CIProvider,
  app: string,
  apiUrl: string,
): CIJobSnippet {
  const url = apiUrl === '' ? PLACEHOLDER_URL : apiUrl
  const cli = activeClient()
  // One step, so the wait follows the deploy it started, not an earlier one.
  const deploy = [
    `${cli} apps deploy ${app} --image "$DEPLOY_IMAGE" --wait --timeout 5m`,
  ]
  switch (provider) {
    case 'gitlab':
      return {
        language: 'yaml',
        code: [
          'deploy:',
          '  image: alpine:3',
          '  variables:',
          `    LEVELRAIL_API_URL: ${url}`,
          `    ${IMAGE_NOTE}`,
          '    DEPLOY_IMAGE: $CI_REGISTRY_IMAGE:$CI_COMMIT_SHA',
          '    LEVELRAIL_CLI_INSTALL_DIR: /usr/local/bin',
          '  id_tokens:',
          '    LEVELRAIL_ID_TOKEN:',
          '      aud: $LEVELRAIL_API_URL',
          '  script:',
          '    - apk add --no-cache curl',
          ...INSTALL.map((line) => `    - ${line}`),
          `    - LEVELRAIL_TOKEN=$(${cli} apps ci token ${app} --provider gitlab)`,
          '    - export LEVELRAIL_TOKEN',
          ...deploy.map((line) => `    - ${line}`),
        ].join('\n'),
      }
    case 'circleci':
      return {
        language: 'yaml',
        code: [
          'jobs:',
          '  deploy:',
          '    docker:',
          '      - image: cimg/base:stable',
          '    environment:',
          `      LEVELRAIL_API_URL: ${url}`,
          '      LEVELRAIL_CLI_INSTALL_DIR: /home/circleci/bin',
          '    steps:',
          '      - run:',
          '          name: Deploy and wait for healthy',
          '          command: |',
          ...[
            ...INSTALL,
            'export PATH="$LEVELRAIL_CLI_INSTALL_DIR:$PATH"',
            IMAGE_NOTE,
            'export DEPLOY_IMAGE="ghcr.io/OWNER/REPO:$CIRCLE_SHA1"',
            'LEVELRAIL_ID_TOKEN=$(circleci run oidc get --claims "{\\"aud\\":\\"$LEVELRAIL_API_URL\\"}")',
            'export LEVELRAIL_ID_TOKEN',
            `LEVELRAIL_TOKEN=$(${cli} apps ci token ${app} --provider circleci)`,
            'export LEVELRAIL_TOKEN',
            ...deploy,
          ].map((line) => `            ${line}`),
        ].join('\n'),
      }
    case 'github':
      return {
        language: 'bash',
        code: [
          '# job needs: permissions: id-token: write',
          `LEVELRAIL_TOKEN=$(${cli} apps ci token ${app} --provider github)`,
          'export LEVELRAIL_TOKEN',
          ...deploy,
        ].join('\n'),
      }
  }
}
