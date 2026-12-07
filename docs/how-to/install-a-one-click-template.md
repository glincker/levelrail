---
title: "How to install a one-click template in Levelrail"
sidebarTitle: "Install a one-click template"
description: "Install a service such as Postgres or an app starter from the Levelrail template catalog in one step, then find its generated credentials."
---

After this guide a template runs as an app on your server, and you know where its generated credentials are.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Open the template catalog">
Choose **Templates** in the sidebar.

<Frame>
  <img src="/assets/screenshots/templates-catalog-light.png" alt="Levelrail template catalog with Starter kits cards" className="block dark:hidden" />
  <img src="/assets/screenshots/templates-catalog.png" alt="Levelrail template catalog with Starter kits cards" className="hidden dark:block" />
</Frame>
</Step>
<Step title="Find the template">
Search by name, or start from the **Starter kits** at the top of the catalog.
</Step>
<Step title="Set up and deploy">
Choose **Deploy** or **Configure and deploy**, fill any required values, then deploy.
</Step>
<Step title="Reveal the generated credentials">
Generated values are stored with the app and stay masked. Open the app's **Environment** tab and choose **Reveal** on the one you need.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli templates list
levelrail-cli templates get node-postgres-starter
levelrail-cli templates deploy node-postgres-starter --name my-app
levelrail-cli apps env get my-app KEY --reveal
```

Replace `KEY` with a variable name the template creates. CLI reveal asks for your password and needs a token with `read:sensitive` and `secrets:reveal`, plus `APP_SECRET_REVEAL_TOKENS=on` on the server.
</Tab>
</Tabs>

## Frequently asked questions

### Where do I find the generated passwords?

On the app's Environment tab, or with `levelrail-cli apps env get APP KEY --reveal`. Values stay masked until you reveal them.

### Can I add my own template?

Yes. See [Add a template](/add-a-template) for the file format and how to import it.

### Will a template update itself?

No. Read [Template upgrades](/template-upgrades) for how deployed templates move to a newer version.

## Related

- [Templates](/templates) lists the catalog, categories and sources.
- [Template catalog](/template-catalog) explains the cards and filters.
