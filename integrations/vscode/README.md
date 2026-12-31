# Levelrail for VS Code

VS Code extension for [Levelrail](https://levelrail.com), an open source self-hosted PaaS: list apps, deploy an image and tail deploy logs from the editor. Levelrail is a Vercel, Heroku and Coolify alternative with git push deploys, preview environments, rollbacks, free HTTPS and managed databases.

[Docs](https://docs.levelrail.com) &middot; [GitHub](https://github.com/glincker/levelrail) &middot; [Live demo](https://demo.levelrail.com)

## Quickstart

1. Set `levelrail.apiUrl` to your control plane, for example `https://levelrail.example.com`.
2. Run "Levelrail: Set API token". The token is kept in VS Code SecretStorage and is only sent to your own control plane.
3. Open the Levelrail view, then run "Levelrail: Deploy app" or "Levelrail: Tail deploy logs".
4. Right click an app to view and edit its variables (sensitive values stay masked), roll back, list previews, read why the last deploy failed or open it in the dashboard.
