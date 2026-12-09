In the dashboard, open **Apps**, choose **New app**, then **Browse templates**, and select Plunk. You do not edit the Compose body. Fill in the form:

1. **AWS region**: the region of your SES account, for example `us-east-1`.
2. **AWS access key ID**: the access key of an IAM user allowed to use SES.
3. **AWS secret access key**: the secret for that access key.
4. **SES configuration set**: the configuration set that reports delivery events.
5. To use your own domain, turn on **Use my own domain** and enter it under **Domain for plunk (port 3000)**. Otherwise you get an automatic address.
6. Select **Deploy**.

With the CLI:

```bash
levelrail-cli templates install plunk --name my-plunk \
  --env AWS_REGION=us-east-1 \
  --env AWS_ACCESS_KEY_ID='your-access-key-id' \
  --env AWS_SECRET_ACCESS_KEY='your-secret-access-key' \
  --env AWS_SES_CONFIGURATION_SET='your-configuration-set' \
  --domain plunk=plunk.example.com
```

The database password and JWT secret are generated for you.
