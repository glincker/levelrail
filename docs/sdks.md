---
title: "SDKs"
description: Go, Python, TypeScript and Swift clients for the Levelrail control plane API, with scoped tokens, cursor pagination, the change stream and deploy helpers.
"og:url": "https://docs.levelrail.com/sdks"
---

Levelrail ships small clients for the control plane API. Each one covers the same core: list apps, follow cursors, stream change events and wait for a deploy. Any other API operation is reachable by its operation id.

| SDK | Path | Dependencies |
| --- | --- | --- |
| Go | `sdk/go/levelrail` in the main module | standard library |
| Python | `sdk/python` | standard library, Python 3.9 or newer |
| TypeScript | `sdk/typescript` | none, uses the built-in `fetch` |
| Swift | `sdk/swift` | Apple platforms only (macOS 12, iOS 15), no packages |

The Swift package covers sign-in, apps, deploys and following changes; see its `README.md` and [Connect another computer](how-to/connect-another-computer.md).

The SDKs are not published to a package registry yet. Install them from a checkout of this repository. The TypeScript package is marked private and is not published.

## Install

Go:

```sh
go get github.com/glincker/levelrail/sdk/go/levelrail
```

Python, from a checkout:

```sh
pip install -e ./sdk/python
```

TypeScript, from a checkout (the package name is a placeholder until an npm scope is chosen):

```sh
cd sdk/typescript && npm install && npm run build
```

## Create a scoped token

Every call sends `Authorization: Bearer <token>`. Give the token only the abilities your code needs. The `read` ability covers listing apps, deploy history and the change stream.

```sh
levelrail-cli tokens create --name ci-reader --abilities read
```

Creating a token needs a signed-in session (the CLI prompts for the username and password). An API token cannot mint another token. Store the value in your secret manager and read it from an environment variable:

```sh
export LEVELRAIL_TOKEN="<the scoped token>"
```

Do not commit the token or print it in logs. The Go and Python clients leave the token out of their error messages and of the Python `repr`.

## List apps

Go:

```go
client := levelrail.New("https://levelrail.example.com", os.Getenv("LEVELRAIL_TOKEN"))
apps, next, err := client.ListApps(ctx, levelrail.ListOptions{Limit: 50})
```

Python:

```python
client = Client("https://levelrail.example.com", os.environ["LEVELRAIL_TOKEN"])
apps, next_cursor = client.list_apps(limit=50)
```

TypeScript:

```ts
import { Levelrail } from "levelrail-sdk-placeholder";

const lr = new Levelrail({
  baseUrl: "https://levelrail.example.com",
  token: process.env.LEVELRAIL_TOKEN,
});
for await (const app of lr.paginate("handleListApps", undefined, { pageSize: 50 })) console.log(app);
```

The dashboard shows curl, CLI, Python and Go versions of this call, filled in with your server address, right after you create a token. More TypeScript usage is in `sdk/typescript/README.md`.

## Pagination

List routes are cursor paged. The server sends the next cursor in the `X-Next-Cursor` header, and an empty value marks the last page. The clients follow the cursor for you.

Go iterates every app with `AllApps`, or any list route with `Paginate`:

```go
for app, err := range client.AllApps(ctx, levelrail.ListOptions{Limit: 100}) {
	if err != nil {
		return err
	}
	fmt.Println(app["name"])
}
```

Python iterates with `all_apps`:

```python
for app in client.all_apps(limit=100):
    print(app.get("name"))
```

Iteration stops on an empty cursor, on an error, or when you break out of the loop. A repeated cursor also stops it.

## Stream changes

`GET /api/v1/events/changes` sends a server-sent event stream. A `ping` event is a heartbeat. Every other event is a nudge that lists the topics that changed. A nudge tells you to refetch, not what the new state is.

Go:

```go
for ev, err := range client.Changes(ctx) {
	if err != nil {
		// Reconnect and refetch on error or end of stream.
		return err
	}
	if !ev.Heartbeat {
		fmt.Println("changed:", ev.Topics)
	}
}
```

Python:

```python
for event in client.changes():
    if not event.get("heartbeat"):
        print("changed:", event.get("topics"))
```

The stream ends when the server closes it or on error. Reconnect and refetch in that case. The Go client exempts streams from its per-call timeout and caps one event at 4 MiB by default. `WithMaxFrameBytes` changes the cap.

## Wait for a deploy and follow its log

Go:

```go
for entry, err := range client.FollowDeployLog(ctx, "web", "latest", levelrail.FollowOptions{}) {
	if err != nil {
		return err
	}
	fmt.Println(entry.Line)
}
_, err := client.WaitForDeploy(ctx, "web", "latest", levelrail.WaitOptions{Timeout: 10 * time.Minute})
```

Python:

```python
for entry in client.follow_deploy_log("web"):
    print(entry["line"])
client.wait_for_deploy("web", timeout=600)
```

A deploy that ends in any state other than healthy raises `levelrail.DeployError` in Go, or `DeployError` in Python, with the server's reason. Running out of time raises `DeployTimeoutError`. Pass a deploy id when you have one.

## Other calls and retries

Go has typed helpers such as `GetApp`, `CreateApp`, `DeployApp`, `RollbackApp`, `ListDeploys`, `GetEnv`, `SetEnv` and `Health`. Any other operation runs through `Invoke`. Python has matching methods and `invoke(operation_id, ...)`.

To make a create or deploy call safe to retry, pass an idempotency key. Go uses `levelrail.WithIdempotencyKey(ctx, key)`. Python uses the `idempotency_key` argument.

## Errors

A non-2xx response becomes `*levelrail.APIError` in Go (fields `Status` and `Message`) and `APIError` in Python. Transport failures are wrapped without the request body or the token.

## Examples

Go examples are in `sdk/go/levelrail/example_test.go`. Python examples are in `sdk/python/examples`. They point at `https://levelrail.example.com`, so replace that URL with your control plane before you run them.

See also the [API reference](/api-reference) for every operation id and the [CLI reference](/cli-reference) for token management.
