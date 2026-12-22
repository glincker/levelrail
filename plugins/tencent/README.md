# Tencent Cloud plugin

Creates, reads and deletes Tencent Cloud CVM instances so Levelrail can provision nodes there. It is a `cloud_provider` plugin and only talks to the regional `cvm` hosts and the international `vpc`, `cbs`, `tat` and `billing` hosts listed in `plugin.yaml` (`vpc` serves security groups and elastic IPs, `cbs` cloud disks, `tat` and `billing` only readiness probes).

**Not yet tested against the live service.** It was written from the official API 3.0 docs and runs only against an in process fake, plus a check of the documented signing steps. Treat the first real run as a trial on a throwaway CAM sub-user.

## Credential

Pass a JSON object with an API key. The secret key signs each request (TC3-HMAC-SHA256) and is never sent, stored or logged.

```json
{"secret_id": "<id>", "secret_key": "<key>", "region_default": "ap-singapore"}
```

`region_default` is optional and only picks the endpoint for account level reads.

## Permissions

Create a CAM sub-user with an API key and attach the `QcloudCVMFullAccess` policy (a CAM sub-user with least privilege is recommended, never the root account key). Security groups use the VPC API, so the sub-user also needs `QcloudVPCFullAccess` or a custom policy for security group actions and `vpc:DescribeAddresses`, and `QcloudCBSReadOnlyAccess` to check the data disks of a server before destroy.

## Readiness and capabilities

Readiness checks the key, the default VPC, the `levelrail-nodes` security group and then probes permissions. Preparing the account creates only that security group, which is free, and never deletes anything.

Probes cannot create or delete: reads, a `DryRun` RunInstances, writes aimed at ids that do not exist, and writes with the required input left out. A permission error names the missing action. Anything that does not decide is unknown, never enabled. Tencent Cloud has no dry run for CreateSecurityGroup or RunCommand, so those probes can only report a denial: network preparation is at best partial, and remote setup is off or unknown. Object storage is not probed.

## Behavior

- Regions are the seven in `plugin.yaml` (Singapore, Hong Kong, Tokyo, Silicon Valley, Virginia, Frankfurt, Jakarta) that the account can use. A server id is `<region>/<instance id>`.
- Sizes come from DescribeInstanceTypeConfigs (up to 8 vCPU and 32 GiB, no GPU or FPGA, the 24 smallest) priced one by one with the read only InquiryPriceRunInstances (pay as you go, 50 GiB premium cloud disk, hourly unit price). A type without an hourly price is skipped, so the spend lock never sees an unpriced size. Prices are reported in USD.
- Images are the newest public Ubuntu 20.04, 22.04 and 24.04 LTS and Debian 11, 12 and 13 images.
- Create looks the host tag up first, then calls RunInstances once with a ClientToken derived from the tag, so a repeat cannot make a second server. The instance is `POSTPAID_BY_HOUR` with a small `TRAFFIC_POSTPAID_BY_HOUR` public bandwidth, tagged `levelrail-provision`, in the shared `levelrail-nodes` security group (ports 80 and 443, 22 when asked, all outbound). It is never retried by the plugin.
- Delete calls TerminateInstances with both release flags off. The system disk and the instance's own public address go with it, and nothing else is deleted. A server that is already gone counts as deleted.
- A data disk or EIP you attached stays. The destroy reports it by id with an error after the server is gone, and destroying again succeeds. A disk that would be released with the instance stops the destroy before anything is terminated, until you detach it or turn that setting off. Snapshots are kept.
- Reads wait and retry on throttling. Writes do not.

## Cost

Instances bill by the hour until deleted. Set Levelrail's spend lock before provisioning.

## Unverified without an account

The signature against a published example (the docs mask their example key, so it is checked only against the documented steps), the currency being USD, the public image names the Ubuntu and Debian match relies on, a size being sellable in the first zone that lists it, a new security group needing the outbound rule, the exact error codes for a missing instance and a duplicate security group rule, that permission is checked before a resource id is looked up (the terminate and security group rule probes rely on it), and the billing and TAT API versions.
