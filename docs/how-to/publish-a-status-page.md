---
title: "How to publish a status page with Levelrail"
sidebarTitle: "Publish a status page"
description: "Turn on a public Levelrail status page, choose the components it shows and post incidents to visitors. Dashboard and CLI steps with examples."
---

After this guide a public status page shows the components you chose, and visitors see incidents as you post them.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Turn on the status page">
Open **Settings, Status page**. Switch on **Publish the status page**, set a title and a description, then save.

<Frame>
  <img src="/assets/screenshots/status-page-admin-light.png" alt="Levelrail status page settings with the publish switch, title and description" className="block dark:hidden" />
  <img src="/assets/screenshots/status-page-admin.png" alt="Levelrail status page settings with the publish switch, title and description" className="hidden dark:block" />
</Frame>
</Step>
<Step title="Add components">
On the **Components** tab, choose **Add component** and add what visitors should see: an app, a domain, or a check URL such as your API health endpoint.
</Step>
<Step title="Check the public page">
Choose **Open the public page**. Open it in a private window to see what visitors see.

<Frame>
  <img src="/assets/screenshots/status-page-public-light.png" alt="Levelrail public status page with overall status, incidents and components" className="block dark:hidden" />
  <img src="/assets/screenshots/status-page-public.png" alt="Levelrail public status page with overall status, incidents and components" className="hidden dark:block" />
</Frame>
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli status-page set --enable --title "Acme status" --description "Live service health"
levelrail-cli status-page components add --kind app --target web --name "Website"
levelrail-cli status-page components add --kind check --target https://api.example.com/health --name "API"
levelrail-cli status-page preview
levelrail-cli status-page incidents create --title "Slow payments" --impact minor --component COMPONENT_ID --body "We are investigating elevated latency."
levelrail-cli status-page incidents update INCIDENT_ID --status resolved --body "Fixed."
```

Replace `COMPONENT_ID` and `INCIDENT_ID` with the ids the CLI prints. `status-page preview` shows what the public page will show.
</Tab>
</Tabs>

## Frequently asked questions

### Can I choose which components are public?

Yes. The public page shows the components you choose to publish, and nothing else.

### How do I tell subscribers about an incident?

Add a webhook with `levelrail-cli status-page webhooks add --url https://hooks.example.com/status --event incident_opened --event incident_resolved`, then test it with `levelrail-cli status-page webhooks test ID`.

### Can I schedule planned maintenance?

Yes. Create an incident with `--kind maintenance`, `--starts` and `--ends` times in RFC 3339 format. See [Status page](/status-page) for the flags.

## Related

- [Status page](/status-page) covers components, incidents, subscribers and webhooks.
- [Status reasons](/status-reasons) explains what each component state means.
