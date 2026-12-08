In the dashboard, open **Apps**, choose **New app**, then **Browse templates**, and select openGym. You do not edit the Compose body. Fill in the form:

1. **Public hostname**: the name people will open, without `https://`, for example `gym.example.com`. It becomes `RP_ID`, and `ORIGIN` is `https://` plus the same name.
2. Turn on **Use my own domain** and enter the same name under **Domain for web (port 80)**. Passkey sign-in only works when the two match.
3. Select **Deploy**.

With the CLI:

```bash
levelrail-cli templates install opengym --name my-opengym \
  --env OPENGYM_HOSTNAME=gym.example.com \
  --domain web=gym.example.com
```
