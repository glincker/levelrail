In the dashboard, open **Apps**, choose **New app**, then **Browse templates**, and select Notifiarr. You do not edit the Compose body. Fill in the form:

1. **Notifiarr API key**: the key from your notifiarr.com profile.
2. To use your own domain, turn on **Use my own domain** and enter it under **Domain for notifiarr (port 5454)**. Otherwise you get an automatic address.
3. Select **Deploy**.

With the CLI:

```bash
levelrail-cli templates install notifiarr --name my-notifiarr \
  --env NOTIFIARR_API_KEY='your-api-key' \
  --domain notifiarr=notifiarr.example.com
```

The web UI password for the `admin` user is generated for you. The `notifiarr.conf` file is built from these values, and you can replace it under **Optional settings**.
