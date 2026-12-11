This template is experimental: turn the mail module on first (`levelrail-cli settings beta-features set mail on`), or it is hidden.

In the dashboard, open **Apps**, choose **New app**, then **Browse templates**, and select Mail server (mox, experimental). You do not edit the Compose body. Fill in the form:

1. **Mail domain**: the domain you want to receive mail for, for example `example.com`.
2. Select **Deploy**.

With the CLI:

```bash
levelrail-cli templates install mail-mox --name my-mail-mox \
  --env MAIL_FIRST_DOMAIN=example.com
```

The admin password is generated for you. The host name, admin address, certificate files and relay settings are under **Optional settings**. The mail ports bind privately after install; see the notes at the top of this page before opening them.
