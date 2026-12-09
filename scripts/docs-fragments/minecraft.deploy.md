In the dashboard, open **Apps**, choose **New app**, then **Browse templates**, and select Minecraft Server. You do not edit the Compose body. Fill in the form:

1. **Accept the Minecraft EULA**: enter `TRUE` only after reading the [Minecraft EULA](https://aka.ms/MinecraftEULA).
2. Select **Deploy**.

With the CLI:

```bash
levelrail-cli templates install minecraft --name my-minecraft \
  --env EULA=TRUE
```

Run the command only if you accept the EULA. Server type, version, memory, whitelist and operators are under **Optional settings**. No web address is created: players connect to TCP 25565, which binds privately until you set a public bind in the app's Network settings and open the port in your firewalls.
