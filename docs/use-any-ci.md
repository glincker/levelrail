---
title: "Use any CI"
description: Build with GitLab CI, CircleCI, Jenkins, Buildkite or any other CI, and let Levelrail host. Templates, exit codes and safe retries.
"og:url": "https://docs.levelrail.com/use-any-ci"
---

You do not need to build on Levelrail. Your CI builds and pushes an image to a registry, then tells Levelrail to deploy it and waits for the result. Levelrail only hosts.

On a runner with Node, get the CLI with `npx levelrail-cli@<version> <command>` or `npm install --global levelrail-cli@<version>` ([details](/install-the-cli#use-the-cli-from-npm)). It is the client only, not the server.

```text
your CI: build image, push to registry  ->  levelrail-cli apps deploy --image --wait
```

## The three steps

1. **Install the CLI** in the job, or call the [API](/api-reference) directly. The installer is `sh install-cli.sh` (download and verify it first, see [Installing](/installing)). Set `LEVELRAIL_CLI_INSTALL_DIR` to a directory you can write to (the default is `/usr/local/bin` for root and `~/.local/bin` otherwise) and `LEVELRAIL_VERSION=vX.Y.Z` to pin a release.
2. **Authenticate with environment variables only.** `LEVELRAIL_API_URL` is your control plane URL and `LEVELRAIL_TOKEN` is an API token with the `read` and `deploy` abilities. `LEVELRAIL_PROFILE` picks a saved profile and is not needed in CI. The CLI also reads `CI=true` (or `LEVELRAIL_CI=true`) and then never prompts, and it does so by itself when stdin or stdout is not a terminal.
3. **Deploy by image and wait, in one command.** Without `--wait`, `apps deploy` returns as soon as the deploy is accepted. A separate `apps wait` right after it can pick up the previous deploy, so use `--wait`, which follows the deploy it started.

```bash
levelrail-cli apps deploy my-app --image registry.example.com/team/my-app:"$TAG" --wait --timeout 5m
```

`apps deploy --wait` follows the new deploy, prints progress on stderr and exits like `apps deploys wait`: 0 healthy, 7 failed, canceled, superseded or blocked, 6 timeout. A deploy held for approval returns at once and says so. Under GitHub Actions it also writes `deploy_id`, `outcome` and, when known, `url` to the step outputs, and a short result to the step summary.

`apps deploy` requires `--image` here; add `--confirm` to deploy into a protected environment. `--timeout` defaults to `10m`.

On GitHub Actions, GitLab CI and CircleCI you can skip the stored token and use [OIDC](#oidc-support) instead. Elsewhere, create the token once and store it in your CI's secret store:

```bash
levelrail-cli tokens create --name ci --preset deployer --expires-in-days 90
```

## Least-privilege token

When you cannot use OIDC, give the CI the smallest token that can deploy. The `deployer` preset grants `read` and `deploy` only, so the token cannot read secrets or change settings. Add a short expiry and, if you use teams, limit it to one project:

```bash
levelrail-cli tokens create --name ci-my-app --preset deployer --expires-in-days 30 \
  --scope-team <TEAM_ID> --scope-project <PROJECT_ID> --scope-role developer
```

The token is shown once. Store it in your CI's secret store as `LEVELRAIL_TOKEN` and rotate it before it expires. See [Teams and roles](/teams-and-roles) for what a scope allows.

## Roll back on failure

`apps deploy --wait` exits 7 when the deploy did not succeed and 6 on timeout. To go back to the previous successful deploy, run this in a step that only runs when the deploy step failed:

```bash
levelrail-cli apps rollback my-app --wait --timeout 5m
```

Without `--image`, `apps rollback` picks the newest earlier successful deploy. With `--wait` it blocks until the rollback deploy is healthy (exit 0, 5 failed, 6 timed out, 7 held for approval). In a shell script:

```bash
if ! levelrail-cli apps deploy my-app --image "$IMAGE" --wait --timeout 5m; then
  levelrail-cli apps rollback my-app --wait
  exit 1
fi
```

On GitHub Actions use `if: failure()` on a step after the deploy step. On GitLab CI use `after_script` or a job with `when: on_failure`. On CircleCI use `when: on_fail`. On Jenkins use `post { failure { ... } }`. On Buildkite run the script above in the same step. Rolling back needs the same `deploy` ability as deploying.

## Exit codes

Branch on these in scripts.

| Code | Meaning |
| --- | --- |
| 0 | Success |
| 1 | Usage error: unknown command, missing argument, bad flag |
| 2 | Valid syntax, but the request is invalid |
| 3 | Could not reach the API (connection refused, DNS, timeout) |
| 4 | The API answered with an error status (401, 403, 409, 429 and so on) |
| 5 | `apps wait`, `apps rollback --wait`: the deploy converged as a failure |
| 6 | Any wait: gave up before the deploy converged |
| 7 | `apps deploy --wait`, `apps deploys wait`: the deploy failed, was canceled, superseded or blocked. `apps rollback --wait`: held for approval. `go-live --wait`: the domain is not live yet |

A job running `apps deploy --wait` fails on any non-zero code, which is what you want.

## Safe retries

`apps deploy` sends an `Idempotency-Key`, so re-running the same job applies the deploy once and replays the first result. The CLI derives the key from the app, the image and the run id. It reads these run variables: `GITHUB_RUN_ID` with `GITHUB_RUN_ATTEMPT`, `CI_PIPELINE_ID` (GitLab CI), `CIRCLE_WORKFLOW_ID` (CircleCI), `BUILDKITE_BUILD_ID` (Buildkite) and `BUILD_TAG` (Jenkins). On GitLab, CircleCI and Buildkite it adds the job id (`CI_JOB_ID`, `CIRCLE_BUILD_NUM`, `BUILDKITE_JOB_ID`), so a retried job applies again. On any other CI it sends no key, so a re-run deploys again and a failed request is not retried. Pass your own key from the CI's build id:

```bash
levelrail-cli apps deploy my-app --image "$IMAGE" --idempotency-key "ci-$BUILD_ID"
```

The CLI retries HTTP 429 and 503 for requests that carry an idempotency key, waiting for `Retry-After`. `LEVELRAIL_RETRY_MAX` (default `3`, `0` turns retry off) and `LEVELRAIL_RETRY_MAX_WAIT` (default `60s`) bound it. See [Deploy from your computer](/deploy-from-cli#safe-retries-in-ci).

## Ready-to-copy pipelines

Each file builds an image, pushes it, deploys it pinned by digest and waits for the rollout to be healthy. A test in the CLI parses every file and fails if a command or flag it uses no longer exists, so they stay current.

| CI | File | Auth |
| --- | --- | --- |
| GitHub Actions | [ci-examples/github-actions-oidc.yml](https://github.com/glincker/levelrail/blob/main/docs/ci-examples/github-actions-oidc.yml) | OIDC, no stored Levelrail secret |
| GitLab CI | [ci-examples/gitlab-ci.yml](https://github.com/glincker/levelrail/blob/main/docs/ci-examples/gitlab-ci.yml) | OIDC (`id_tokens`), no stored Levelrail secret |
| CircleCI | [ci-examples/circleci.yml](https://github.com/glincker/levelrail/blob/main/docs/ci-examples/circleci.yml) | OIDC, no stored Levelrail secret |
| Jenkins | [ci-examples/token/jenkins.groovy](https://github.com/glincker/levelrail/blob/main/docs/ci-examples/token/jenkins.groovy) | Stored deployer token |
| Buildkite | [ci-examples/token/buildkite.yml](https://github.com/glincker/levelrail/blob/main/docs/ci-examples/token/buildkite.yml) | Stored deployer token |

Each file needs a CI trust on the app once (see [OIDC support](#oidc-support)). The job then runs `levelrail-cli apps ci token my-app --provider <github|gitlab|circleci>`, which swaps the job's identity token for a deploy token that expires after 15 minutes. On GitLab and CircleCI the token is read from `LEVELRAIL_ID_TOKEN`, or from the variable named by `--id-token-env`. `apps github-actions token` and `apps github-actions trust` still work as deprecated aliases of `apps ci token` and `apps ci trust`.

## Deploy by digest from a build-complete hook

If your CI already built and pushed the image and you would rather call the API than install the CLI, send the deploy straight to the same endpoint `apps deploy` uses. There is no separate webhook to set up:

```bash
curl -fsS -X POST "$LEVELRAIL_API_URL/api/v1/apps/my-app/deploys" \
  -H "Authorization: Bearer $LEVELRAIL_TOKEN" \
  -H "Idempotency-Key: ci-$BUILD_ID" \
  -H "Content-Type: application/json" \
  -d '{"image": "registry.example.com/team/my-app@sha256:<digest>"}'
```

- `image` takes `name:tag`, `name@sha256:digest` or `name:tag@sha256:digest`. Pin by digest so a re-pushed tag can never change what runs.
- The token needs the `read` (to poll the result) and `deploy` abilities on the app, the same as the CLI. An OIDC exchange token from GitHub, GitLab or CircleCI works here too.
- The `Idempotency-Key` makes a retried hook apply once: a repeat with the same key and body within 24 hours replays the first response, and the same key with a different body is refused.
- Deploy freezes, protected environment approvals (add `"confirm": true`), deploy policies and rate limits apply exactly as they do to any other deploy, and the call is recorded in the audit log.
- A `202` means accepted. Poll `GET /api/v1/apps/my-app/deploy-attempts`, or run `levelrail-cli apps deploys wait my-app <deploy-id>` with the `deploy_id` from the response, to learn whether it became healthy.

The CLI equivalent is `levelrail-cli apps deploy my-app --image registry.example.com/team/my-app@sha256:<digest>`.

## OIDC support

A CI trust lets one pipeline identity deploy one app. The exchange endpoint (`POST /api/v1/ci/oidc-exchange`) verifies the job's identity token, finds a trust on the app that matches it, and returns a token that can only read and deploy that app for 15 minutes. With no matching trust the answer is `403` and nothing is granted.

| Provider | Trust flags | Repository is | Ref and environment are matched against |
| --- | --- | --- | --- |
| GitHub Actions | `--repo OWNER/REPO` | `repository` | `ref`, `environment` |
| GitLab CI | `--provider gitlab --repo group/project`, `--issuer` for self-managed, `--no-protected-ref` to opt out | `project_path` | `ref` and `ref_type` (as `refs/heads/<branch>` or `refs/tags/<tag>`), `environment`, `ref_protected` |
| CircleCI | `--provider circleci --org-id <ORG_ID> --repo <PROJECT_ID>` | `oidc.circleci.com/project-id` | `oidc.circleci.com/vcs-ref`, and `--environment <CONTEXT_ID>` must appear in `oidc.circleci.com/context-ids` |

```bash
levelrail-cli apps ci trust add my-app --repo OWNER/REPO --ref refs/heads/main
levelrail-cli apps ci trust add my-app --provider gitlab --repo OWNER/REPO --ref refs/heads/main
levelrail-cli apps ci trust add my-app --provider gitlab --issuer https://gitlab.example.com --repo team/my-app --ref 'refs/tags/v*'
levelrail-cli apps ci trust add my-app --provider circleci --org-id <ORG_ID> --repo <PROJECT_ID> --ref refs/heads/main --environment <CONTEXT_ID>
levelrail-cli apps ci trust list my-app
```

The same fields go to `POST /api/v1/apps/{name}/ci/trusts` as `provider`, `issuer`, `org_id`, `repository`, `ref_pattern`, `environment` and `protected_ref_only`.

How tokens are checked:

- **Issuers are an allowlist.** GitHub's issuer is fixed. A GitLab or CircleCI token is only considered when its `iss` equals, exactly, the issuer of a trust on that app (`https://gitlab.com`, your self-managed URL, or `https://oidc.circleci.com/org/<ORG_ID>`). Keys are fetched from that configured issuer (`<issuer>/oauth/discovery/keys` on GitLab, `<issuer>/.well-known/jwks-pub.json` on CircleCI), never from a URL inside the token.
- **Audience.** The token's `aud` must be the dashboard URL set in Settings. Set it in `id_tokens` on GitLab, and with `circleci run oidc get --claims '{"aud":"..."}'` on CircleCI (the default CircleCI token's audience is the organization ID, which is refused).
- **Signatures.** Only RS256 and ES256 are accepted, the token must name its key with `kid`, and `exp`, `nbf` and `iat` are checked.
- **Key fetching** uses https only, refuses hosts that resolve to private, loopback or link-local addresses, does not follow redirects to other hosts, and refetches on an unknown key at most once per refresh interval.
- **GitLab safe defaults.** A GitLab trust accepts only protected branches and tags (`ref_protected`), unless it is created with `--no-protected-ref` (API: `"protected_ref_only": false`); the response then carries a warning, because any developer who can push a matching branch or tag could deploy. Pipelines with `pipeline_source` `merge_request_event` or `external_pull_request_event` are always refused, since a merge request from a fork can run in the parent project with its project path and a branch named `main`. When the trust names an environment, the token must also carry `environment_protected: true`, because any job can declare an environment.
- **Who may add a trust.** The caller needs `write:sensitive` and `deploy` on the app, so a trust never grants more than its creator holds. A self-managed GitLab issuer (anything other than `https://gitlab.com`) needs a root user, since whoever runs that issuer can mint tokens.
- **Token age.** Tokens older than `APP_CI_OIDC_MAX_TOKEN_AGE` (default `1h`) are refused, and so are tokens without `iat` while a maximum age applies.
- **Audit.** Trust create and delete write `ci_oidc_trust.created` and `ci_oidc_trust.deleted` audit entries with the provider and issuer. Every issued token writes `ci_oidc_exchange.issued`; refusals write `ci_oidc_exchange.refused` with the reason, at most one row per app, provider and reason per `APP_CI_OIDC_AUDIT_WINDOW` (default `1m`, with a suppressed count). Entries carry the app, provider and a hash of the subject, never the token.
- **Logs** carry the app, the trust ID and a shortened subject, never the token.

| Variable | Default | Effect |
| --- | --- | --- |
| `APP_CI_OIDC_CLOCK_SKEW` | `1m` | Allowed clock drift for `exp`, `nbf` and `iat` |
| `APP_CI_OIDC_MAX_TOKEN_AGE` | `1h` | Refuse tokens whose `iat` is older than this, or that have no `iat`; `0` or `off` disables it |
| `APP_CI_OIDC_AUDIT_WINDOW` | `1m` | One refused-exchange audit row per app, provider and reason per window |
| `APP_CI_OIDC_AUDIT_MAX_KEYS` | `1000` | Most refusal windows tracked at once; past this, refusals are not audited until one closes |
| `APP_CI_OIDC_JWKS_TIMEOUT` | `10s` | Timeout for one key fetch |
| `APP_CI_OIDC_JWKS_MAX_BYTES` | `262144` | Largest key set accepted |
| `APP_CI_OIDC_JWKS_MIN_REFRESH` | `5m` | Shortest gap between two key fetches for one issuer |
| `APP_CI_OIDC_JWKS_TTL` | `1h` | How long fetched keys are reused |

These variables apply to GitLab and CircleCI. GitHub tokens are verified as before. Buildkite OIDC is not accepted yet; use an API token there.

### Stacks

Stack trusts (`POST /api/v1/stacks/{name}/oidc-trusts`, root only) take the same `provider`, `issuer`, `org_id` and `protected_ref_only` fields and the same checks as app trusts, for plan and apply from GitLab CI and CircleCI. An apply trust additionally needs an exact branch or tag ref and an environment (a protected one on GitLab), and a GitLab apply trust always requires protected refs; a plan-only GitLab trust may opt out and then returns the warning. Merge request pipelines are refused. Create and exchange write `stack.oidc_trust_create` and `stack.oidc_exchange` audit entries with the provider and issuer. Stack trusts have no CLI command yet; use the API.

### Downgrading

Rolling back to v0.8.8 or earlier makes the older control plane ignore the `provider` column, so it would treat a GitLab or CircleCI trust row as a GitHub trust on the same path. Delete every non-GitHub trust (`apps ci trust list` then `trust remove`) before you downgrade.

## GitLab CI

Set `LEVELRAIL_API_URL` under **Settings > CI/CD > Variables** (not a secret). Add the trust once, then request an ID token for the control plane in the job.

```yaml
deploy:
  stage: deploy
  image: docker:27
  services: [docker:27-dind]
  rules:
    - if: $CI_COMMIT_BRANCH == $CI_DEFAULT_BRANCH
  id_tokens:
    LEVELRAIL_ID_TOKEN:
      aud: $LEVELRAIL_API_URL
  variables:
    IMAGE: $CI_REGISTRY_IMAGE:$CI_COMMIT_SHA
    LEVELRAIL_CLI_INSTALL_DIR: /usr/local/bin
  script:
    - docker login -u "$CI_REGISTRY_USER" -p "$CI_REGISTRY_PASSWORD" "$CI_REGISTRY"
    - docker build -t "$IMAGE" .
    - docker push "$IMAGE"
    - apk add --no-cache curl
    - curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh
    - curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
    - grep ' install-cli.sh$' checksums.txt | sha256sum -c -  # macOS: shasum -a 256 -c -
    - sh install-cli.sh
    - LEVELRAIL_TOKEN=$(levelrail-cli apps ci token my-app --provider gitlab)
    - export LEVELRAIL_TOKEN
    - levelrail-cli apps deploy my-app --image "$IMAGE" --wait --timeout 5m
```

`CI_PIPELINE_ID` is read for the idempotency key, so no extra flag is needed. The control plane must be able to pull `$IMAGE`, so add the registry credentials to the app first. To keep using an API token instead, store it as a masked, protected variable `LEVELRAIL_TOKEN` and drop the `id_tokens` block and the token lines.

## CircleCI

Put `LEVELRAIL_API_URL` in a context (here `levelrail`) and require that context's ID in the trust with `--environment`.

```yaml
version: 2.1
jobs:
  deploy:
    docker:
      - image: cimg/base:stable
    environment:
      LEVELRAIL_CLI_INSTALL_DIR: /home/circleci/bin
    steps:
      - checkout
      - setup_remote_docker
      - run:
          name: Build and push
          command: |
            echo "$REGISTRY_PASSWORD" | docker login ghcr.io -u "$REGISTRY_USER" --password-stdin
            docker build -t "ghcr.io/example/my-app:$CIRCLE_SHA1" .
            docker push "ghcr.io/example/my-app:$CIRCLE_SHA1"
      - run:
          name: Deploy to Levelrail
          command: |
            curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/install-cli.sh
            curl -fsSLO https://github.com/glincker/levelrail/releases/latest/download/checksums.txt
            grep ' install-cli.sh$' checksums.txt | sha256sum -c -  # macOS: shasum -a 256 -c -
            sh install-cli.sh
            export PATH="$LEVELRAIL_CLI_INSTALL_DIR:$PATH"
            LEVELRAIL_ID_TOKEN=$(circleci run oidc get --claims "{\"aud\":\"$LEVELRAIL_API_URL\"}")
            export LEVELRAIL_ID_TOKEN
            LEVELRAIL_TOKEN=$(levelrail-cli apps ci token my-app --provider circleci)
            export LEVELRAIL_TOKEN
            levelrail-cli apps deploy my-app \
              --image "ghcr.io/example/my-app:$CIRCLE_SHA1" \
              --idempotency-key "circle-$CIRCLE_WORKFLOW_ID" \
              --wait --timeout 5m
workflows:
  main:
    jobs:
      - deploy:
          context: levelrail
          filters:
            branches:
              only: main
```

## Jenkins

Create two **Secret text** credentials with the ids `levelrail-api-url` and `levelrail-token` under **Manage Jenkins > Credentials**. The complete `Jenkinsfile` is [ci-examples/token/jenkins.groovy](https://github.com/glincker/levelrail/blob/main/docs/ci-examples/token/jenkins.groovy); the dashboard shows the same file for your app under **Deploy settings**, and `levelrail-cli apps ci template my-app jenkins` prints it.

The single-quoted `sh` strings keep Groovy from interpolating the secrets into the command line, and Jenkins masks the credential values in the log.

## Buildkite

Keep the secrets in your agent environment hook, a secrets manager plugin, or **Pipeline Settings**. Do not put them in `pipeline.yml`. The complete pipeline is [ci-examples/token/buildkite.yml](https://github.com/glincker/levelrail/blob/main/docs/ci-examples/token/buildkite.yml); `levelrail-cli apps ci template my-app buildkite` prints it for your app.

`$$` stops Buildkite from expanding the variable at upload time. `LEVELRAIL_API_URL` and `LEVELRAIL_TOKEN` must already be in the step's environment.

## Gate on the result

- `apps wait`, `backups restore --wait`, `backups trigger --wait`, `backups restore-as-new --wait`, `app-volume-backups restore-as-new --wait`, `apps backups run --wait`, `databases major-upgrade --wait`, `pitr restore --wait`, `apps rollback --wait`, `apps previews create --wait` and `apps previews wait` (print the URL) and `environments promote --wait` (or `--dry-run` first) take `--timeout`.
- So do `backups verify --wait`, `app-volume-backups verify --wait`, `databases upgrade-now --wait`, `databases external-backups <name> --run --wait`, `apps builds trigger --wait` and `nodes runtime-update <node-id> --confirm docker --wait`.
- `nodes wait <id> --for online` blocks until the node is up.
- `upgrade check` exits 0 when ready and 1 when blocked; `doctor` exits 1 on any finding in every output format.
- Exit 0 is success, 1 or 5 is a failed run or gate, 6 is a timeout.

## Troubleshooting

| Symptom | Likely cause and fix |
| --- | --- |
| Exit 4, `401` from `apps ci token` | The identity token was refused: its issuer is not on a trust of this app, its audience is not the dashboard URL, it expired, or the key fetch failed. |
| Exit 4, `403` from `apps ci token` | No trust matches the project, ref or environment (or the GitLab ref is not protected while the trust requires it). Check `apps ci trust list`. |
| Exit 4, `401` | The token is missing, wrong, revoked or expired. Check `LEVELRAIL_TOKEN` reaches the step (masked or protected variables are not exposed to unprotected branches). |
| Exit 4, `403` | The token lacks the `read` or `deploy` ability for this app, or an IAM policy denies it. Create it with `--preset deployer`. |
| Exit 4, `409` on deploy | The app is in a protected environment. Add `--confirm` to `apps deploy`. |
| Exit 4, `429` | Rate limited. The CLI already retries with the idempotency key; raise `LEVELRAIL_RETRY_MAX` or `LEVELRAIL_RETRY_MAX_WAIT` if it runs out. |
| Exit 3 | The runner cannot reach `LEVELRAIL_API_URL`. Check DNS, firewall and the URL. |
| Exit 5 or 7 | The deploy ran and failed. Read the app's deploy log, or see [Deploy failures](/deploy-failures). |
| Exit 6 | The wait hit `--timeout` first. The deploy may still finish; raise `--timeout` or check the app. |
| Image cannot be pulled | The control plane needs registry credentials for a private registry. |

## Next steps

- [Deploying from GitHub Actions](/github-actions): the OIDC, no stored secret path.
- [CLI reference](/cli-reference): `apps deploy` and its wait flags in full.
- [Identity and access](/identity-and-access): token abilities and presets.
