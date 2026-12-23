# Alibaba Cloud plugin

Creates, reads and deletes Alibaba Cloud ECS instances so Levelrail can provision nodes there. It is a `cloud_provider` plugin and only talks to the ECS and VPC regional hosts (`ecs.<region>.aliyuncs.com`, `vpc.<region>.aliyuncs.com`) and `sts.aliyuncs.com`, as listed in `plugin.yaml`.

Unit tests run against an in process fake that checks the V3 signature, plus the documented signature example. A guarded live test (below) exists for a throwaway RAM user.

## Credentials

1. In the RAM console create a RAM user with programmatic access.
2. Attach `AliyunECSFullAccess` to it (or a custom policy limited to `ecs:*` on one resource group). Listing leftovers also needs `vpc:DescribeEipAddresses`, and removing a tagged address needs `vpc:ReleaseEipAddress`.
3. Create an AccessKey for that user and store the id and secret.

```json
{"access_key_id": "<id>", "access_key_secret": "<secret>", "region_default": "ap-southeast-1"}
```

`region_default` is optional and only picks the endpoint for account level reads. The official Alibaba Cloud Go SDK signs each request (ACS3-HMAC-SHA256) with static keys from the call only, and its default credential chain and retries are off. The secret is never sent, stored or logged.

Main account (Cloud account) keys are refused: validation calls STS `GetCallerIdentity` and rejects an `Account` identity with "This is a main account key". There is no override. A RAM user or an assumed role is accepted. If the identity cannot be checked (network failure) the credential is not accepted and the error is retryable.

**Credential modes.** `plugin.yaml` declares `ram-user` (recommended) and `sts-role`; the host adds a `mode` key to the credential JSON, which the plugin accepts. In `sts-role` mode `role_arn` is required.

**Short lived role (optional).** Add `"role_arn": "acs:ram::<account id>:role/<role>"` (and optionally `"role_session_name"`). The plugin then calls STS `AssumeRole` with the RAM user key (900 second lifetime, the minimum), signs the ECS calls with the temporary key and the `x-acs-security-token` header, and drops the temporary key when the call ends. The RAM user needs `AliyunSTSAssumeRoleAccess` and the role needs the ECS policy.

**Limit and rotation.** An account may hold two active AccessKeys per RAM user. To rotate: create the second key, switch Levelrail to it, then delete the old one.

For the billing check also attach `AliyunBSSReadOnlyAccess` (action `bss:DescribeAcccount`, spelled that way by Alibaba). Object storage is not probed, so it always reads as not checked.

## Behavior

- Regions are the seven in `plugin.yaml` (Singapore, Tokyo, Virginia, Frankfurt, Hong Kong, Silicon Valley, Jakarta) that the account can use. A server id is `<region>/<instance id>`.
- Sizes come from DescribeInstanceTypes (x86, up to 8 vCPU and 32 GiB, no GPU, the 24 smallest) priced one by one with the read only DescribePrice (pay as you go, hourly). The system disk category is chosen per type and zone from DescribeAvailableResource in the order `cloud_essd`, `cloud_auto`, `cloud_efficiency`, `cloud_ssd`, and the size is the larger of 40 GiB and the image minimum. The price and the create use the same category and size. A type with no usable category, or without a price, is skipped, so the spend lock never sees an unpriced size. The currency (USD or CNY) is the one the account bills in, passed through as returned.
- Images are the newest public Ubuntu 20.04, 22.04 and 24.04 LTS and Debian 11, 12 and 13 images.
- Create looks the host tag up first, then calls RunInstances once with a ClientToken derived from the tag, so a repeat cannot make a second server. The instance is pay as you go with a small pay by traffic public bandwidth, tagged `levelrail-provision`, in the shared `levelrail-nodes` security group (ports 80 and 443, 22 when asked). It is never retried by the plugin.
- Before the first create in a region the plugin finds or makes a shared network: the VPC `levelrail-vpc` (10.84.0.0/16), one vSwitch per zone (`levelrail-vsw-<zone>`, 10.84.<zone letter>.0/24) and the security group inside that VPC, all tagged `levelrail-managed`. It looks them up by name and tag first, and each create carries a fixed ClientToken, so repeated and concurrent creates reuse one network. A name or address conflict is read again and reused. It waits a bounded time for the VPC and vSwitch to become Available.
- Delete calls DeleteInstance with Force. The system disk made at create is released with the instance, and nothing else is deleted. A server that is already gone counts as deleted.
- A data disk or EIP you attached stays. The destroy reports it by id with an error after the server is gone, and destroying again succeeds. A disk of yours with `DeleteWithInstance` on would go with the server, so the destroy stops before deleting anything until you detach it or turn that off. Snapshots are never deleted, and manual snapshots keep billing. The shared VPC, vSwitches and security group are never deleted, because other servers use them. They cost nothing, and you can remove them in the console once no server is left.
- Reads wait and retry on throttling. Writes do not.

## Cost

Instances bill by the hour until deleted. Set Levelrail's spend lock before provisioning.

## Unverified without an account

The hourly unit of DescribePrice TradePrice, the exact response shape of DescribeAvailableResource, and the exact error codes for a missing instance and a duplicate security group rule.

## Live test

It creates one small server, checks it, deletes it, and removes only the network parts it made itself. It needs a throwaway RAM user (never the main account key). The price ceiling is 0.05 USD per hour (0.35 CNY), the run is capped at 10 minutes, and a cleanup step removes anything carrying the test tag even when a step fails. Credentials come only from the environment and are never printed.

```sh
LEVELRAIL_LIVE_ALIBABA=1 ALIBABA_ACCESS_KEY_ID=... ALIBABA_ACCESS_KEY_SECRET=... ALIBABA_DEFAULT_REGION=us-east-1 \
  go test -tags live_alibaba -run TestLiveAlibaba -v -count=1 ./plugins/alibaba/
```
