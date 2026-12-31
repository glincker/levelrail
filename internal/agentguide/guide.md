# Operate apps with {{cli}}

Set APP_API_URL and APP_API_TOKEN. Never print or store the token.
Add --json for machine readable output. Stay inside the app you were asked about.

## Find things

```
{{cli}} apps list
{{cli}} attention
{{cli}} commands search <words>
```

## Deploy

```
{{cli}} apps detect
{{cli}} init
{{cli}} apps preflight <app>
{{cli}} apps deploy <app>
{{cli}} apps wait <app>
```

A push to the tracked branch also deploys. Do not assume it worked: `apps wait` blocks, and its exit code says whether it succeeded.

## Diagnose and roll back

```
{{cli}} apps status <app>
{{cli}} apps deploys list <app>
{{cli}} apps deploys show <app> <deploy-id>
{{cli}} apps diagnose <app>
{{cli}} apps logs <app>
{{cli}} apps deploys rollback-to <app> <deploy-id>
```

Read the failure before changing anything, and change one thing per attempt. When production is down, roll back first.

## Setup

```
{{cli}} agents doctor
{{cli}} agents skills install
```
