In the dashboard, open **Apps**, choose **New app**, then **Browse templates**, and select YOURLS. You do not edit the Compose body. Fill in the form:

1. **Admin password**: the password for the admin login.
2. To use your own domain, turn on **Use my own domain** and enter it under **Domain for yourls (port 8080)**. Otherwise you get an automatic address.
3. Select **Deploy**.

With the CLI:

```bash
levelrail-cli templates install yourls --name my-yourls \
  --env YOURLS_PASS='your-password' \
  --domain yourls=go.example.com
```

The database passwords are generated for you. The admin username is `admin`; change it under **Optional settings** (`YOURLS_USER`).
