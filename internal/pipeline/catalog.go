package pipeline

import (
	"fmt"
	"sort"
)

// CatalogTemplate is a ready-to-save starter pipeline file.
type CatalogTemplate struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Language    string   `json:"language"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
	YAML        string   `json:"yaml,omitempty"`
}

// Catalog returns the built-in starter pipelines sorted by language then name.
func Catalog() []CatalogTemplate {
	out := make([]CatalogTemplate, len(catalog))
	copy(out, catalog)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Language != out[j].Language {
			return out[i].Language < out[j].Language
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// CatalogByID looks up one starter pipeline.
func CatalogByID(id string) (CatalogTemplate, error) {
	for _, t := range catalog {
		if t.ID == id {
			return t, nil
		}
	}
	return CatalogTemplate{}, fmt.Errorf("pipeline: unknown template %q", id)
}

var catalog = []CatalogTemplate{
	{
		ID: "node-ci", Name: "Node test and build", Language: "node",
		Description: "Install, lint, test, then build the app image on every push and pull request.",
		Tags:        []string{"test", "build"},
		YAML: `version: 1
name: node-ci
on:
  push:
    branches: [main]
  pull_request: {}
  manual: {}
stages: [test, build]
jobs:
  test:
    stage: test
    image: node:22
    retries: 1
    steps:
      - run: npm ci
      - run: npm run lint --if-present
      - run: npm test --if-present
  build:
    stage: build
    steps:
      - uses: build
        id: image
`,
	},
	{
		ID: "node-deploy", Name: "Node test, build and deploy", Language: "node",
		Description: "Test, build, ask for approval, then deploy blue-green from main.",
		Tags:        []string{"test", "build", "deploy", "approval"},
		YAML: `version: 1
name: node-release
on:
  push:
    branches: [main]
  manual: {}
stages: [test, build, deploy]
jobs:
  test:
    stage: test
    image: node:22
    steps:
      - run: npm ci
      - run: npm test --if-present
  build:
    stage: build
    steps:
      - uses: build
        id: image
  ship:
    stage: deploy
    steps:
      - uses: approval
        with:
          message: Deploy to production?
          approvers: deploy
      - uses: deploy
        with:
          strategy: blue-green
`,
	},
	{
		ID: "node-matrix", Name: "Node version matrix", Language: "node",
		Description: "Run the test suite against several Node versions in parallel.",
		Tags:        []string{"test", "matrix"},
		YAML: `version: 1
name: node-matrix
on:
  pull_request: {}
  push:
    branches: [main]
jobs:
  test:
    image: node:${{ matrix.node }}
    matrix:
      node: ["20", "22"]
    steps:
      - run: npm ci
      - run: npm test --if-present
`,
	},
	{
		ID: "go-ci", Name: "Go vet and test", Language: "go",
		Description: "Vet and test a Go module, then build the app image.",
		Tags:        []string{"test", "build"},
		YAML: `version: 1
name: go-ci
on:
  push:
    branches: [main]
  pull_request: {}
  manual: {}
stages: [test, build]
jobs:
  test:
    stage: test
    image: golang:1.23
    steps:
      - run: go vet ./...
      - run: go test ./... -short
  build:
    stage: build
    steps:
      - uses: build
        id: image
`,
	},
	{
		ID: "go-release", Name: "Go tagged release", Language: "go",
		Description: "On a version tag, test, build and deploy after approval.",
		Tags:        []string{"release", "deploy", "approval"},
		YAML: `version: 1
name: go-release
on:
  tag:
    patterns: ["v*"]
stages: [test, build, deploy]
jobs:
  test:
    stage: test
    image: golang:1.23
    steps:
      - run: go test ./...
  build:
    stage: build
    steps:
      - uses: build
        id: image
  ship:
    stage: deploy
    steps:
      - uses: approval
        with:
          message: Ship this tag?
          approvers: deploy
      - uses: deploy
`,
	},
	{
		ID: "python-ci", Name: "Python test and build", Language: "python",
		Description: "Install requirements, run pytest, then build the app image.",
		Tags:        []string{"test", "build"},
		YAML: `version: 1
name: python-ci
on:
  push:
    branches: [main]
  pull_request: {}
  manual: {}
stages: [test, build]
jobs:
  test:
    stage: test
    image: python:3.12
    retries: 1
    steps:
      - run: pip install -r requirements.txt
      - run: pip install pytest
      - run: pytest -q
  build:
    stage: build
    steps:
      - uses: build
        id: image
`,
	},
	{
		ID: "static-site", Name: "Static site build and deploy", Language: "static",
		Description: "Build a static site with npm and deploy on every push to main.",
		Tags:        []string{"build", "deploy"},
		YAML: `version: 1
name: static-site
on:
  push:
    branches: [main]
  manual: {}
stages: [build, deploy]
jobs:
  site:
    stage: build
    image: node:22
    artifacts: [dist]
    steps:
      - run: npm ci
      - run: npm run build
  ship:
    stage: deploy
    needs: [site]
    steps:
      - uses: deploy
`,
	},
	{
		ID: "docker-deploy", Name: "Dockerfile build and deploy", Language: "docker",
		Description: "Build the repository Dockerfile and deploy it, no test stage.",
		Tags:        []string{"build", "deploy"},
		YAML: `version: 1
name: docker-deploy
on:
  push:
    branches: [main]
  manual: {}
stages: [build, deploy]
jobs:
  build:
    stage: build
    steps:
      - uses: build
        id: image
  ship:
    stage: deploy
    steps:
      - uses: deploy
        with:
          strategy: blue-green
      - uses: notify
        with:
          message: deployed
`,
	},
	{
		ID: "monorepo-paths", Name: "Monorepo with path filters", Language: "monorepo",
		Description: "Test the api and web folders independently, only when their files change.",
		Tags:        []string{"test", "monorepo"},
		YAML: `version: 1
name: monorepo
on:
  push:
    branches: [main]
    paths: ["api/**", "web/**"]
  pull_request:
    paths: ["api/**", "web/**"]
jobs:
  api:
    image: golang:1.23
    steps:
      - run: cd api && go test ./...
  web:
    image: node:22
    steps:
      - run: cd web && npm ci
      - run: cd web && npm test --if-present
`,
	},
	{
		ID: "github-release", Name: "Draft GitHub release with notes", Language: "any",
		Description: "On a version tag, build and deploy, then draft a GitHub release with notes from the commits for a person to publish.",
		Tags:        []string{"release", "deploy", "github"},
		YAML: `version: 1
name: github-release
on:
  tag:
    patterns: ["v*"]
stages: [build, deploy, release]
jobs:
  build:
    stage: build
    steps:
      - uses: build
        id: image
  ship:
    stage: deploy
    steps:
      - uses: deploy
  publish:
    stage: release
    steps:
      - uses: release
`,
	},
	{
		ID: "nightly-job", Name: "Nightly scheduled job", Language: "any",
		Description: "Run a script on a cron schedule and on demand, for cleanups and reports.",
		Tags:        []string{"cron", "schedule"},
		YAML: `version: 1
name: nightly
on:
  schedule: ["0 3 * * *"]
  manual: {}
  api: true
jobs:
  nightly:
    image: alpine:3.20
    timeout: 30m
    steps:
      - run: echo "replace this step with your nightly task"
`,
	},
	{
		ID: "rust-ci", Name: "Rust check and test", Language: "rust",
		Description: "Run clippy and the test suite, then build the app image.",
		Tags:        []string{"test", "build"},
		YAML: `version: 1
name: rust-ci
on:
  push:
    branches: [main]
  pull_request: {}
  manual: {}
stages: [test, build]
jobs:
  test:
    stage: test
    image: rust:1.83
    cache:
      - key: rust-ci-deps
        path: /usr/local/cargo/registry
    steps:
      - run: cargo clippy --all-targets -- -D warnings
      - run: cargo test
  build:
    stage: build
    steps:
      - uses: build
        id: image
`,
	},
	{
		ID: "java-gradle", Name: "Java Gradle test and build", Language: "java",
		Description: "Run the Gradle tests, then build the app image.",
		Tags:        []string{"test", "build"},
		YAML: `version: 1
name: java-gradle
on:
  push:
    branches: [main]
  pull_request: {}
  manual: {}
stages: [test, build]
jobs:
  test:
    stage: test
    image: gradle:8-jdk21
    cache:
      - key: java-gradle-deps
        path: /home/gradle/.gradle
    steps:
      - run: gradle test --no-daemon
  build:
    stage: build
    steps:
      - uses: build
        id: image
`,
	},
	{
		ID: "java-maven", Name: "Java Maven test and build", Language: "java",
		Description: "Run the Maven tests, then build the app image.",
		Tags:        []string{"test", "build"},
		YAML: `version: 1
name: java-maven
on:
  push:
    branches: [main]
  pull_request: {}
  manual: {}
stages: [test, build]
jobs:
  test:
    stage: test
    image: maven:3.9-eclipse-temurin-21
    cache:
      - key: java-maven-deps
        path: /root/.m2
    steps:
      - run: mvn -B verify
  build:
    stage: build
    steps:
      - uses: build
        id: image
`,
	},
	{
		ID: "php-composer", Name: "PHP Composer test and build", Language: "php",
		Description: "Install Composer packages, run PHPUnit, then build the app image.",
		Tags:        []string{"test", "build"},
		YAML: `version: 1
name: php-composer
on:
  push:
    branches: [main]
  pull_request: {}
  manual: {}
stages: [test, build]
jobs:
  test:
    stage: test
    image: composer:2
    cache:
      - key: php-composer-deps
        path: /tmp/cache
    steps:
      - run: composer install --no-interaction --prefer-dist
      - run: vendor/bin/phpunit
  build:
    stage: build
    steps:
      - uses: build
        id: image
`,
	},
	{
		ID: "ruby-bundler", Name: "Ruby Bundler test and build", Language: "ruby",
		Description: "Install gems, run the test suite, then build the app image.",
		Tags:        []string{"test", "build"},
		YAML: `version: 1
name: ruby-bundler
on:
  push:
    branches: [main]
  pull_request: {}
  manual: {}
stages: [test, build]
jobs:
  test:
    stage: test
    image: ruby:3.3
    cache:
      - key: ruby-bundler-deps
        path: /usr/local/bundle
    steps:
      - run: bundle install
      - run: bundle exec rake test
  build:
    stage: build
    steps:
      - uses: build
        id: image
`,
	},
	{
		ID: "dotnet-ci", Name: "dotnet test and build", Language: "dotnet",
		Description: "Restore, test, then build the app image.",
		Tags:        []string{"test", "build"},
		YAML: `version: 1
name: dotnet-ci
on:
  push:
    branches: [main]
  pull_request: {}
  manual: {}
stages: [test, build]
jobs:
  test:
    stage: test
    image: mcr.microsoft.com/dotnet/sdk:8.0
    cache:
      - key: dotnet-ci-deps
        path: /root/.nuget/packages
    steps:
      - run: dotnet restore
      - run: dotnet test --no-restore
  build:
    stage: build
    steps:
      - uses: build
        id: image
`,
	},
	{
		ID: "bun-ci", Name: "Bun test and build", Language: "bun",
		Description: "Install with Bun, run the tests, then build the app image.",
		Tags:        []string{"test", "build"},
		YAML: `version: 1
name: bun-ci
on:
  push:
    branches: [main]
  pull_request: {}
  manual: {}
stages: [test, build]
jobs:
  test:
    stage: test
    image: oven/bun:1
    cache:
      - key: bun-ci-deps
        path: /root/.bun/install/cache
    steps:
      - run: bun install --frozen-lockfile
      - run: bun test
  build:
    stage: build
    steps:
      - uses: build
        id: image
`,
	},
	{
		ID: "deno-ci", Name: "Deno check and test", Language: "deno",
		Description: "Format check, lint and test with Deno, then build the app image.",
		Tags:        []string{"test", "build"},
		YAML: `version: 1
name: deno-ci
on:
  push:
    branches: [main]
  pull_request: {}
  manual: {}
stages: [test, build]
jobs:
  test:
    stage: test
    image: denoland/deno:2.1.0
    cache:
      - key: deno-ci-deps
        path: /deno-dir
    steps:
      - run: deno fmt --check
      - run: deno lint
      - run: deno test
  build:
    stage: build
    steps:
      - uses: build
        id: image
`,
	},
	{
		ID: "container-publish", Name: "Container publish with OIDC", Language: "docker",
		Description: "Build the image, then log in to a registry with a short-lived OIDC token and push it.",
		Tags:        []string{"build", "oidc", "registry"},
		YAML: `version: 1
name: container-publish
on:
  tag:
    patterns: ["v*"]
  manual: {}
stages: [build, publish]
jobs:
  build:
    stage: build
    steps:
      - uses: build
        id: image
  publish:
    stage: publish
    needs: [build]
    image: alpine:3.20
    oidc:
      audience: registry.example.com
    steps:
      - run: echo "exchange PIPELINE_OIDC_TOKEN for a registry login, then push the image"
`,
	},
	{
		ID: "build-then-promote", Name: "Build, stage, then promote", Language: "any",
		Description: "Deploy to a staging app, wait for approval, then promote the same image to production.",
		Tags:        []string{"build", "deploy", "promote", "approval"},
		YAML: `version: 1
name: build-then-promote
on:
  push:
    branches: [main]
  manual: {}
stages: [build, staging, production]
jobs:
  build:
    stage: build
    steps:
      - uses: build
        id: image
  staging:
    stage: staging
    needs: [build]
    steps:
      - uses: deploy
  production:
    stage: production
    needs: [staging]
    steps:
      - uses: approval
        with:
          message: Promote to production?
          approvers: deploy
      - uses: promote
        with:
          from: my-app-staging
          to: my-app
`,
	},
	{
		ID: "notify-on-failure", Name: "Test with failure notice", Language: "any",
		Description: "Run a test command and send a notification when it fails.",
		Tags:        []string{"test", "notify"},
		YAML: `version: 1
name: notify-on-failure
on:
  push:
    branches: [main]
  schedule: ["0 6 * * *"]
  manual: {}
jobs:
  check:
    image: alpine:3.20
    steps:
      - run: echo "replace this step with your test command"
      - uses: notify
        if: failure()
        with:
          message: pipeline failed
`,
	},
	{
		ID: "monorepo-matrix-cache", Name: "Monorepo matrix with cache", Language: "monorepo",
		Description: "Test several packages in parallel with a shared dependency cache, only when their files change.",
		Tags:        []string{"test", "monorepo", "matrix", "cache"},
		YAML: `version: 1
name: monorepo-matrix
on:
  push:
    branches: [main]
    paths: ["packages/**"]
  pull_request:
    paths: ["packages/**"]
jobs:
  test:
    image: node:22
    matrix:
      package: [api, web, shared]
    cache:
      - key: monorepo-npm
        path: /root/.npm
    steps:
      - run: cd packages/${{ matrix.package }} && npm ci
      - run: cd packages/${{ matrix.package }} && npm test --if-present
`,
	},
}
