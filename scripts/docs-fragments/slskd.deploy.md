In the dashboard, open **Apps**, choose **New app**, then **Browse templates**, and select slskd. You do not edit the Compose body. Fill in the form:

1. **Soulseek username**: your account name on the Soulseek network.
2. **Soulseek password**: your password on the Soulseek network.
3. To use your own domain, turn on **Use my own domain** and enter it under **Domain for slskd (port 5030)**. Otherwise you get an automatic address.
4. Select **Deploy**.

With the CLI:

```bash
levelrail-cli templates install slskd --name my-slskd \
  --env SLSK_USERNAME='your-username' \
  --env SLSK_PASSWORD='your-password' \
  --domain slskd=slskd.example.com
```

The password for the web interface is generated for you.
