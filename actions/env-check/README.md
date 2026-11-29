# Levelrail env check

Fails a workflow when the target app is missing env keys the repo declares, or its env contract is not met. Only key names are sent to your server, never values.

```yaml
- uses: GLINCKER/levelrail/actions/env-check@main
  with:
    app: web
    server: ${{ vars.LEVELRAIL_URL }}
    token: ${{ secrets.LEVELRAIL_TOKEN }}
    file: .env.example
```

Each problem shows as an error annotation on the file that declared the key. See the [env contract guide](https://docs.levelrail.com/env-contract).
