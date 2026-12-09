In the dashboard, open **Apps**, choose **New app**, then **Browse templates**, and select Tinyauth. You do not edit the Compose body. Fill in the form:

1. **Users**: comma-separated `username:bcrypt-hash` pairs. Create a hash with the `tinyauth user create` command.
2. To use your own domain, turn on **Use my own domain** and enter it under **Domain for tinyauth (port 3000)**. Otherwise you get an automatic address.
3. Select **Deploy**.

With the CLI:

```bash
levelrail-cli templates install tinyauth --name my-tinyauth \
  --env TINYAUTH_USERS='username:bcrypt-hash' \
  --domain tinyauth=auth.example.com
```

Keep the single quotes in the CLI command: a bcrypt hash contains `$` characters.
