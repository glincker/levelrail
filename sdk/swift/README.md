# Levelrail Swift client

Connect, sign in, list apps and deploys, and follow changes from a macOS or iOS app.
It is not published to a registry; add it as a local package from a checkout.

```swift
let client = try LevelrailClient(baseURL: url, certificateFingerprint: internalCertificate)
let server = try await client.instance()
// Show server.fingerprint and ask the person to compare it with the dashboard.
await client.trust(server)
let login = try await client.startDeviceLogin(clientName: "My Mac", access: .read)
// Open login.verificationURIComplete and show login.userCode.
let token = try await client.awaitDeviceToken(login)
// Keep token.token and server in the keychain.

let apps = try await client.apps()
for try await event in client.follow(inboxAfter: savedCursor) {
    // .changes, .inbox, .resync
}
```

Pass `certificateFingerprint` only for an internal certificate. A different certificate or
server identity stops the client before the token is sent. Test with `swift test`.
