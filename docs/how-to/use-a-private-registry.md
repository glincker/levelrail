---
title: "How to use a private registry"
sidebarTitle: "Use a private registry"
description: "Save a login for a private container registry, deploy an image that needs it, and read the pull error when the login is wrong."
---

After this guide an app can pull a private image. You save the login once, attach it to the app, deploy, and know where to look when the pull fails.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Save the login">
Open **Settings**, then **Registry credentials**. Pick the vendor tile, or open the generic form. Enter the username and the password or token, then choose **Test connection**. It authenticates the login and stores nothing.
</Step>
<Step title="Save the credential">
When the test passes, choose **Save credential**. The secret is encrypted and never shown again.
</Step>
<Step title="Attach it to the app">
Open the app's deploy settings and pick the login under **Registry login**. Then deploy the app as usual.
</Step>
<Step title="Read a pull error">
If the deploy stops at the image pull, read the error it shows. A rejected login usually means the token is wrong or expired: test the login again, save a new token, and deploy again.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli registry credentials vendors
levelrail-cli registry credentials add --vendor ghcr --username octocat
levelrail-cli registry credentials test <id>
levelrail-cli apps create --name web --image ghcr.io/acme/web:1.0 --port 3000 --registry-credential my-registry
levelrail-cli apps update web --registry-credential my-registry
```

`registry credentials vendors` lists the vendor presets. `registry credentials test` checks a saved login against its registry. `--registry-credential` takes the name of the saved login. Pass `--registry-credential ""` to `apps update` to clear it.

To fix an existing app in one step, `apps registry-login` saves a login, attaches it and redeploys:

```bash
levelrail-cli apps registry-login web --username octocat
levelrail-cli apps registry-login web --credential my-registry
```

The password is prompted for, or read from stdin (there is no password flag). Add `--yes` when stdin is not a terminal.
</Tab>
</Tabs>

## Check it worked

Run `levelrail-cli registry credentials test <id>` and expect a success. Then deploy the app and confirm it reaches running. After you rotate a token, update the saved login too, because it holds a copy of the token.

## Frequently asked questions

### The login passes the test but the pull still fails. Why?

The image name or tag may be wrong, or the login may not have read access to that repository. Check the image path against the registry and the token's scopes.

### I rotated the token. Do I need to change the app?

Update the saved login with the new token, then run the test again. Deploy the app once more if it is still stuck on the old error.

### Can I delete a login that apps still use?

Yes. **Delete** lists the apps that pull with it. Choose another login for the same registry host and use **Move apps and delete**, or the old login is kept.

## Related

- [Deploy a Docker app](/how-to/deploy-a-docker-app)
- [Set environment variables and secrets](/how-to/set-environment-variables-and-secrets)
- [Private registries](/private-registries)
