In the dashboard, open **Apps**, choose **New app**, then **Browse templates**, and select Anubis. You do not edit the Compose body. Fill in the form:

1. **Upstream URL**: the site to protect, reachable from the Anubis container, for example `http://my-app:8080`.
2. To use your own domain, turn on **Use my own domain** and enter it under **Domain for anubis (port 8923)**. Otherwise you get an automatic address.
3. Select **Deploy**.

With the CLI:

```bash
levelrail-cli templates install anubis --name my-anubis \
  --env ANUBIS_TARGET=http://my-app:8080 \
  --domain anubis=www.example.com
```

The signing key is generated for you. **Difficulty** is under **Optional settings** (`ANUBIS_DIFFICULTY`, default 4).
