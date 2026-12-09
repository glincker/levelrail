In the dashboard, open **Apps**, choose **New app**, then **Browse templates**, and select UnPoller. You do not edit the Compose body. Fill in the form:

1. **UniFi controller URL**: for example `https://192.168.1.1`.
2. **UniFi username**: a local read-only user on the controller.
3. **UniFi password**: the password of that user.
4. Select **Deploy**.

With the CLI:

```bash
levelrail-cli templates install unpoller --name my-unpoller \
  --env UNIFI_URL=https://192.168.1.1 \
  --env UNIFI_USER='your-username' \
  --env UNIFI_PASSWORD='your-password'
```

The `up.conf` file is built from these values, and you can replace it under **Optional settings**. The template can serve the metrics endpoint (port 9130) on a domain, but the endpoint has no sign-in, so keep it private or put it behind auth.
