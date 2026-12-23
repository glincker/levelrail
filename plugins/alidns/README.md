# Alibaba Cloud DNS plugin

Lists domains and manages DNS records in Alibaba Cloud DNS (Alidns, API 2015-01-09) for the control plane, on the public `dns_provider` plugin contract.

Kind `dns_provider`, ability `read`, outbound hosts `alidns.aliyuncs.com` and `sts.aliyuncs.com`.

## Credential

The stored credential is one JSON object, handed over on every call and never stored or logged by the plugin:

```json
{"access_key_id": "LTAI...", "access_key_secret": "...", "role_arn": "acs:ram::<account id>:role/<role>"}
```

`role_arn` (and optional `role_session_name`) is optional: the plugin then assumes the role for one 15 minute session per operation and signs with the temporary key. A main account key is refused (checked with STS GetCallerIdentity before any DNS call): create a RAM user. The SDK default credential chain, environment keys and config files are never read.

## Least privilege

AliyunDNSFullAccess works, a custom policy limited to your zones is better:

```json
{
  "Version": "1",
  "Statement": [
    {
      "Effect": "Allow",
      "Action": [
        "alidns:DescribeDomains",
        "alidns:DescribeDomainRecords",
        "alidns:AddDomainRecord",
        "alidns:UpdateDomainRecord",
        "alidns:DeleteDomainRecord"
      ],
      "Resource": "acs:alidns:*:*:domain/<your-domain>"
    }
  ]
}
```

`DescribeDomains` lists every domain the key can see, so zone listing may need a wider resource than record changes.

## Behaviour

- Records use the default line only. The apex is `@`, wildcards are `*` or `*.name`. Full names such as `www.example.com.` are reduced to the RR.
- Upsert: an identical (name, type, value) record is a success with no write (the TTL is updated by record id when it differs). A, AAAA and CNAME replace the first record at the name. TXT, MX, SRV, CAA and NS add a value next to the others, so two ACME challenge values coexist.
- A `DomainRecordDuplicate` answer is resolved by reading the record back: success when it exists, an error otherwise.
- Delete removes only records whose name, type and value all match, and a record that is already gone is a success.
- TXT values are stored raw: one pair of surrounding quotes is dropped. MX and SRV values start with the priority, `10 mail.example.com`.
- TTL: the free tier minimum is 600 seconds and the maximum 86400. A lower value is rejected with an error, never changed; 0 means 600. Paid plans allow lower values: set `ALIDNS_MIN_TTL` for the plugin.
- Not supported: proxied or CDN records, geo or ISP lines, other record types.
- Reads retry Alibaba throttling, writes are never repeated. Messages never carry the key in any encoding.

## Use

```bash
scripts/plugins-build.sh all alidns
levelrail-cli plugins install --manifest dist/plugins/alidns/plugin.yaml --signature dist/plugins/alidns/plugin.sig --approve read
levelrail-cli plugins enable alidns
levelrail-cli plugins dns-provider alidns
```

## Tests

`go test ./plugins/alidns`. Tested only against an in process fake of the API: error codes for a missing record on delete and a missing domain are taken from the documentation and have not been confirmed on a live account.
