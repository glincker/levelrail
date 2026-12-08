---
title: "How to add another server (node) to Levelrail"
sidebarTitle: "Add another server"
description: "Enroll a second server as a Levelrail node so it can run apps. Mint a join token, run the installer on the server and confirm it shows online."
---

After this guide a second server shows as online in Levelrail and can run apps.

You need a second Linux server that can reach the control plane on port 9443.

<Tabs>
<Tab title="Dashboard">
<Steps>
<Step title="Set the advertise host">
On the control plane, set `APP_AGENT_ADVERTISE_HOST` to the address the new server uses to reach it, then restart Levelrail. Without it the node stays pending.
</Step>
<Step title="Open the nodes page">
Open **Servers** in the sidebar and choose **Add node**.

<Frame>
  <img src="/assets/screenshots/nodes-light.png" alt="Levelrail Nodes page listing servers with status and the Add node button" className="block dark:hidden" />
  <img src="/assets/screenshots/nodes.png" alt="Levelrail Nodes page listing servers with status and the Add node button" className="hidden dark:block" />
</Frame>
</Step>
<Step title="Enroll with a join token">
Under **Use a machine you already have**, choose **Enroll with a join token** and generate it.
</Step>
<Step title="Run the command on the new server">
Copy the Docker, Podman or agent binary command and run it on the new server. The token is single use and expires after 15 minutes by default.
</Step>
<Step title="Confirm the node is online">
Back on the nodes page, the new node shows as online. You can now place apps on it.
</Step>
</Steps>
</Tab>
<Tab title="CLI">
```bash
levelrail-cli nodes add --name worker-1
# run the printed command on the new server, then:
levelrail-cli nodes list
levelrail-cli nodes health NODE_ID
```

`nodes add` prints the install command with the token filled in. Add `--mesh` to join the WireGuard mesh. To provision over SSH instead, use `levelrail-cli nodes ssh-provision --host 192.0.2.10 --user root --key-file ~/.ssh/id_ed25519 --name worker-2`.
</Tab>
</Tabs>

## Frequently asked questions

### The join token was refused. What now?

Tokens are single use and expire after 15 minutes by default. Mint a new one with `levelrail-cli nodes add --name worker-1`.

### Can Levelrail install the agent over SSH?

Yes. Choose **Add node**, then **Connect over SSH**. The wizard shows the server's host key fingerprints for you to confirm before it asks for credentials.

### How do I move an app to the new node?

Run `levelrail-cli apps set-node web NODE_ID`, or let auto-placement choose.

## Related

- [Multi-node](/multi-node) covers node roles, placement and the mesh.
- [Add node over SSH](/add-node-over-ssh) has the full SSH provisioning flow.
