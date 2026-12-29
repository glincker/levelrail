---
title: "Private registries"
description: Connect container registries with vendor presets and give builds private npm, PyPI, Maven, NuGet, Cargo, Go and RubyGems packages through secret mounts.
"og:url": "https://docs.levelrail.com/private-registries"
---

Two different things live under **Settings > Registry credentials** (`/settings/registry-credentials`):

- **Container registries** are where your images are pulled from. A credential here is a username and a password or token.
- **Package registries** are where a build installs dependencies from. A credential here is mounted into the Dockerfile build as a secret.

## Container registry vendors

Each vendor tile opens a dialog you can deep link to, for example `/settings/registry-credentials?connect=ghcr`. The preset pre-fills the host, names the auth method and lists the scopes the token needs. **Test connection** authenticates the typed credential against the registry and stores nothing. **Save credential** stores it, encrypted at rest and never shown again.

| Vendor | Host | Username | Password | Scopes to grant |
| --- | --- | --- | --- | --- |
| Docker Hub | `docker.io` | Docker Hub user | Personal access token | Read-only to pull |
| GitHub Container Registry | `ghcr.io` | GitHub user | Personal access token (classic) | `read:packages`, plus `write:packages` to push |
| GitLab | `registry.gitlab.com` | Deploy token user | Deploy token or PAT | `read_registry`, plus `write_registry` to push |
| AWS ECR | `<account>.dkr.ecr.<region>.amazonaws.com` | `AWS` | `aws ecr get-login-password` output | `ecr:GetAuthorizationToken`, `BatchGetImage`, `GetDownloadUrlForLayer`, `BatchCheckLayerAvailability` |
| Google Artifact Registry | `<region>-docker.pkg.dev` | `_json_key` | Service account key JSON | `roles/artifactregistry.reader` |
| Azure Container Registry | `<name>.azurecr.io` | Token name or app id | Token or service principal secret | `AcrPull` |
| Harbor | your host | `robot$name` | Robot secret | Pull on the project |
| Quay | `quay.io` | `org+robot` | Robot token | Read on the repository |
| JFrog Artifactory | `<name>.jfrog.io` | User | Identity token | Read on the Docker repository |
| Sonatype Nexus | your host and port | User | Password | `nx-repository-view-docker-*-read` |
| Docker v2 | your host | User | Password or token | Pull |

ECR tokens last 12 hours. The preset records a 12 hour expiry so the existing expiry reminder fires, but the control plane does not refresh the token itself yet: re-issue it with the CLI before it lapses.

The table lists which services pull with each credential.

```bash
levelrail-cli registry credentials vendors
levelrail-cli registry credentials add --vendor ghcr --username octocat
levelrail-cli registry credentials add --vendor ecr --registry-host 123456789012.dkr.ecr.eu-west-1.amazonaws.com
levelrail-cli registry credentials test <id>
levelrail-cli registry credentials delete <id>
```

`add` reads the password from stdin or a no-echo prompt when `--password` is omitted. Every command takes `--json`.

## Which credential a pull uses

An app pulls with the registry credential attached to it: `--registry-credential` on the CLI, or `build.registryCredential` in `app.yaml`. With none attached, the pull is anonymous.

```bash
levelrail-cli apps create --name my-app --image ghcr.io/acme/my-app:1.0 --port 3000 --registry-credential my-registry
levelrail-cli apps update my-app --registry-credential my-registry
levelrail-cli apps update my-app --registry-credential ""
```

The value is the credential's name. The second command attaches it to an app that already exists, the third clears it. In the dashboard, open the app's deploy settings and pick it under **Registry login**.

Turn on the `registry.match_credentials_by_host` setting to let such an app use the oldest saved credential for its image's registry host instead. It is off by default and applies live. While it is on, any app can pull whatever that credential can read.

A host match does not skip the image scan. The scanner gets no registry credential, so for a private image the [scan gate](/supply-chain) follows its usual failure policy.

## Sign in with a connected Git account

For a registry that belongs to a Git provider you have already connected, the **Add registry login** dialog offers **Use** with that account's name, so you do not paste a token. A copy of the token is stored in the login, so update the login too when you rotate the token.

## Replace a login and delete the old one

In **Settings > Registry credentials**, **Delete** shows the apps that pull with the login. Pick another login for the same registry host and choose **Move apps and delete**. The new login is tested first, then the apps are changed one at a time, and each shows moved, skipped, failed or unclear. Before an app is changed, the new login lists the tags of its image. If the registry refuses, the app stays on the old login. An image on another registry host, or a server that cannot browse registries, cannot be checked: the app is moved, marked as not checked, and the old login is not deleted for you. Keep the page open until it finishes. Leaving stops the run and deletes nothing. A second run picks up what is left.

The old login is deleted only when every app moved, a second read finds nothing still using it, and you are root with no organization or project selected. **Delete anyway** skips those checks.

Changing an app's login restarts nothing: the new one is used at the next image pull. These are not moved:

- `app.yaml` and stack files that name the old login, including those saved with a git source. They are not checked. The next deploy puts the old name back, and it fails once the login is deleted.
- The image mirror setting `registry.mirror_credential`. When it names the login, the dashboard keeps the login until you change the setting.
- Apps with no login that pull with it by registry host (`registry.match_credentials_by_host`).

## Fix an expired login and redeploy

After a registry token expires, replace it and redeploy the apps it broke in one command:

```bash
levelrail-cli registry-credentials update <id> --name my-registry --registry-host ghcr.io --username me --password-stdin --redeploy-failed
levelrail-cli registry-credentials refresh <id> --redeploy-failed   # ECR, Artifact Registry, ACR
```

The command tests the saved login first and stops if it fails. It then lists each app with this credential attached whose newest deploy failed with [`registry_auth_failed`](/deploy-failures#registry_auth_failed) because the image pull itself was refused, with its current image and the image to run, asks once, and redeploys them one at a time. Add `--yes` to skip the question, or `--dry-run` to see the list and change nothing.

Not redeployed, only listed with the next command: failures where only the logs mention a refused login, `image_pull_failed` (the tag may be wrong) and builds that failed on the login (rebuild them). A protected environment still needs its own confirmation, and an approval rule still needs a second person. Apps that only match this credential by registry host are not listed.

Without `--redeploy-failed`, `update` and `refresh` name the affected apps and print the command.

## A tag that does not exist

Creating an app, updating its image or deploying a named image first asks the registry about the tag. When the registry answers that there is no such tag, the request is refused with `image_not_found` and nothing is saved. The message names up to three existing tags, for example `closest tags: 1.29, 1.28, latest`. Levelrail never swaps the tag for you.

- An unreachable, rate limited or unclear registry never blocks the request.
- A "no such tag" answer from a login that worked, attached or matched by host, refuses. It is only a warning when the server's own pull could differ: the login could not be used, a saved credential matches the host but was not used, an image mirror applies, or the app runs on a remote server.
- The check and the tag list share `apps.image_check_timeout_seconds`. A tag list that fails or is too slow only drops the suggestion.
- Tags are only listed with a stored login you may use, never with a token issued by the built-in registry. Very long tag lists give no suggestion.

## Docker Hub

Add Docker Hub under Integrations with your Docker Hub user name and an access token. Levelrail checks the token with Docker Hub when you save it and refuses one Docker Hub rejects.

- Personal access token: pick the Read-only repository permission to see private repositories. Public Repo Read-only works for public images only.
- Organization access token: use the organization name as the user name and grant `scope-image-pull`, `scope-repository-read`, `scope-tag-read` and `scope-repository-list`. Without the list scope Docker Hub leaves private repositories out of lists without an error.
- Never grant a write scope. Docker Hub does not report a token's permission level and Levelrail never attempts a write, so it cannot prove a token is read-only.
- Docker Hub does not expose when a token expires. The status shows the expiry only if you recorded one.

`GET /api/v1/registry-credentials/{id}/dockerhub` returns whether the token is valid, its kind, the scopes Docker granted, which checks passed and the pull limit. `GET /api/v1/registry-credentials/{id}/limits` returns only the pull limit (limit, remaining, window and source), read with a request that does not use a pull. Both appear in `GET /api/v1/connections` health as well. Anonymous pulls share a limit per IP address, which a shared server can use up; a token raises it. When Docker Hub answers 429, the failure is reported as `registry_rate_limited` (see [deploy failures](/deploy-failures#registry_rate_limited)).

Settings (applied live, the environment variable only seeds the default): `registry.dockerhub.limit_warn_percent`, `registry.dockerhub.limits_cache_seconds`, `registry.dockerhub.tag_page_size` and `registry.dockerhub.use_credential`, the switch that turns the token off for docker.io pulls. Doctor reports a rejected token and a low or empty pull limit.

## Pull everything through a company mirror

Point image pulls at Artifactory or another pull-through mirror. Set it in Settings, Registry credentials, Image mirror, or with `levelrail-cli settings runtime set KEY VALUE`.

1. Save a registry credential whose host is the mirror (skip for anonymous mirrors). Use a read only account limited to the mirrored repositories.
2. Set the mirror:

| Setting | Example | Result for `nginx` |
| --- | --- | --- |
| `registry.mirror_prefix` with `registry.mirror_all_pulls` on | `art.example.com/remote` | `art.example.com/remote/docker.io/library/nginx` |
| `registry.mirror_rules` | `docker.io=art.example.com/dockerhub` | `art.example.com/dockerhub/library/nginx` |

3. Set `registry.mirror_credential` to the credential name.

`registry.mirror_all_pulls` is off by default. With it off, `registry.mirror_prefix` covers only the node agent and BuildKit images, and only rules redirect other pulls. The prefix covers Docker Hub, ghcr.io, quay.io, registry.k8s.io, gcr.io, public.ecr.aws, mcr.microsoft.com, lscr.io, docker.elastic.co and registry.gitlab.com. Digests are kept. An image with its own registry credential is pulled directly, and that credential is never sent to the mirror.

### Remote servers and builds

Remote servers follow the same mirror. The policy and login travel with each request over the agent's authenticated connection and are kept in memory only. Older agents are not sent them and pull as before, so update the agent. Buildah builds use the mirror too. On a Linux host the login is written to a memory backed directory (`$XDG_RUNTIME_DIR` or `/run`) for the length of the build. Without one, or with `chroot` isolation, the build pulls anonymously.

In builds, the login is granted only to pull requests for repositories under a mirror path. BuildKit builds therefore need a mirror that issues bearer tokens: a mirror that only accepts basic authentication must allow anonymous pulls for builds. A rule whose target is a bare host covers every repository on it, so add a path.

Not covered: ko builds, `# syntax=` frontends on the engine's built in BuildKit, registry lookups for update checks and signatures, and images a pipeline step or your own command pulls.

## Run your own registry

The catalog has a template for the open source Docker registry with basic auth, `docker-registry-auth` (image `registry:3`, port 5000, data in the `registry_auth_data` volume). There is also an open one, `registry`, with no auth. Do not expose that one to the internet. Levelrail also has a built in registry, see `levelrail-cli registry enable` in the [CLI reference](/cli-reference#registry).

These steps show the template route. They have not been run end to end on a test host yet, so check each step on a non production server first.

### 1. Deploy it with your own login

The template generates its username and password at deploy time and stores them as secrets. There is no documented command to read them back, so set your own values instead. Save the template, replace the two generated tokens, and map a domain to the `registry` service:

```bash
levelrail-cli templates get docker-registry-auth --output json | jq -r .compose > registry.compose.yaml
sed -i.bak 's/\$SERVICE_USER_REGISTRY/ci/; s/\$SERVICE_PASSWORD_REGISTRY/CHANGE-ME-LONG-PASSWORD/' registry.compose.yaml
printf 'x-levelrail-domains:\n  registry: registry.example.com\n' >> registry.compose.yaml
levelrail-cli compose preview -f registry.compose.yaml
levelrail-cli compose deploy registry -f registry.compose.yaml
```

The registry builds an htpasswd file with bcrypt from those two values every time it starts. Point DNS for `registry.example.com` at your server first. HTTPS is issued automatically once DNS resolves, see [Add a domain and go live](/domains-and-ingress#add-a-domain-and-go-live). Do not allow port 5000 through your firewall; clients use the domain on 443.

### 2. Push from a laptop

```bash
docker login registry.example.com -u ci
docker tag my-app:1.0 registry.example.com/team/my-app:1.0
docker push registry.example.com/team/my-app:1.0
```

The push prints a line like `1.0: digest: sha256:... size: ...`. Copy the `sha256:` value. That is the digest.

### 3. Give Levelrail the login

```bash
levelrail-cli registry-credentials create --name my-registry --registry-host registry.example.com --username ci --password 'CHANGE-ME-LONG-PASSWORD'
levelrail-cli registry-credentials test <id>
```

`test` signs in to the registry without pulling anything. `repositories` and `tags` list what you pushed:

```bash
levelrail-cli registry-credentials tags <id> team/my-app
```

### 4. Deploy from the private image by digest

```bash
levelrail-cli apps create --name my-app --image registry.example.com/team/my-app@sha256:DIGEST --port 3000 --registry-credential my-registry
```

A digest names exact image content, so a later push to the same tag cannot change what runs. To update, push a new image and deploy its new digest.

### Not yet

- Reading the generated registry login back from Levelrail. Use your own values as above.
- A `--digest` flag. The digest goes in the image reference.

## Package registries for builds

A package registry credential holds an ecosystem, a URL, an optional username and a token. It applies to every build, one project or one app, and the narrowest scope wins when two registries share an ecosystem.

| Ecosystem | Secret id | What is generated |
| --- | --- | --- |
| npm | `npmrc` | `.npmrc` with `registry` and `_authToken` or basic auth |
| PyPI | `pip_conf` | `pip.conf` with `index-url` |
| Maven | `maven_settings` | `settings.xml` with a server and a mirror |
| NuGet | `nuget_config` | `nuget.config` with source credentials |
| Cargo | `cargo_config` | `config.toml` with the registry index and token |
| Go | `netrc` | `.netrc`, plus the `GOPROXY` and `GOPRIVATE` build args |
| RubyGems | `bundle_config` | Bundler config with the gem host credential |

The files reach the build as BuildKit secret mounts, so they are never part of an image layer or the build cache key. Mount the one you need in your Dockerfile:

```dockerfile
RUN --mount=type=secret,id=npmrc,target=/root/.npmrc npm ci
RUN --mount=type=secret,id=pip_conf,target=/etc/pip.conf pip install -r requirements.txt
RUN --mount=type=secret,id=netrc,target=/root/.netrc go mod download
```

Only non-secret values (`GOPROXY`, `GOPRIVATE`) are passed as build args. The secret values are masked in build progress and logs before they are recorded in the deploy history.

```bash
levelrail-cli registry package-registries add --ecosystem npm --name corp-npm --url https://npm.example.com/repo
levelrail-cli registry package-registries list
levelrail-cli registry package-registries test <id>
levelrail-cli registry package-registries delete <id>
```

**Test** makes one authenticated request to the URL and reports whether it was reachable and accepted the credential.

### Limits

- Secret mounts apply to Dockerfile builds on the control plane. A build dispatched to a remote build node fails with a clear error instead of building without credentials, and Railpack and pipeline `build-only` steps do not receive them yet. The wiring points are `internal/build/router.go` (`Router.Build`), `internal/build/remote.go` (`RemoteRequest`) and `internal/deploy/build_only.go`.
- There is no automatic token rotation reminder. Rotate by deleting and re-adding the registry.

## Access

Listing and reading usage needs `read`. Adding, testing and removing credentials needs `write:sensitive`. Credential values are never returned by the API.

Attaching a registry credential to an app, or naming it in a deploy spec, needs `read:sensitive` on `registry-credential:<id>`. A refusal answers the same `registry_credential_not_found` as an unknown name. Team scoped members need an explicit IAM allow for that resource, their base abilities do not count. A team policy that allows `read:sensitive` on `*` or `registry-credential:*` grants every credential, so prefer listing credential ids. An app that already uses a credential keeps it on update.

## Keeping copies in your registry

A saved registry login can hold copies of the outside images your apps run. Pick it in **Keep a copy**, or pass `--registry <id>` (and `--namespace <path>` if the registry needs a project path) to `levelrail-cli images keep`. The login is only sent to the host and port it is saved for, and to the known sign in hosts of Docker Hub and GitLab.com. A registry that signs in through any other host cannot hold copies: Levelrail could not check them, so it refuses before uploading. See [Images](/images).
