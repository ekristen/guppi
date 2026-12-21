# Design: AWS credentials for aws-nuke's integration tests

Status: static keys, 2026-12-17. The policies are in `hack/aws-sandbox/`.

## What it's for

An aws-nuke change is proven by an integration test against real AWS: create the
resource, find it with the resource's Lister, `Remove()` it, list again. The
lab's boxes have had no AWS credentials, so changes have been proven by mock tests
and API references only (Mulder's CONFIRM on a stub test says real AWS wasn't
exercised). lab/aws-nuke's `CLAUDE.md` says how a box writes and runs these tests.
This file covers the credentials and the account they reach.

## The account

The account the `aws-static` discobox secret already pointed at: a member of
the operator's AWS Organization, used for nothing else. That account is the boundary. The
policies below narrow what a box can do in it, but none of them is airtight on its
own.

- An account alias (aws-nuke refuses an account without one, or one containing
  `prod`), and a budget alert.
- `hack/aws-sandbox/scp.json` as an SCP on the account: no billing, account or
  CloudTrail changes, no reservations or subscriptions, nothing outside
  `us-east-1`, for anyone but `OrganizationAccountAccessRole`.
- `hack/aws-sandbox/rcp.json` as a resource control policy, with the
  Organization's ID filled in. This closes the gap IAM can't: a box may create a
  role or a bucket, key, queue or secret policy that trusts an account outside
  the Organization, and use it from outside after the box is gone. The RCP denies
  any caller from outside the Organization, AWS services excepted.

## The key: static, for now

One IAM user, `discobox-aws-nuke`, with `user-allow.json` and `user-deny.json`
attached as customer-managed policies named `discobox-aws-nuke-allow` and
`discobox-aws-nuke-deny` (the deny policy protects them by that prefix). Its key
goes into the discobox secret `aws-static` (type `aws`, mode `static`):

```bash
discobox secret update aws-static --access-key-id AKIA… --secret-access-key-file <file>
```

or `discobox secret create --name aws-static --type aws --mode static …` if it's
recreated. (Flags as fork-main's `cli/internal/cli/secret.go` spells them; check
`discobox secret update --help`.)

The user must not be named `aws-nuke-testing-*`: boxes may create users with that
prefix, and the sweeper deletes them.

`user-allow.json` allows everything, on purpose: aws-nuke has hundreds of resource
types, and a test for any of them needs that service's create, list and delete.
`user-deny.json` takes away, whatever the allow says:

| Statement | What it stops |
|---|---|
| `OnlyUsEast1` | Every regional call outside `us-east-1`. Global services are exempt. Expect to add one the first time a test is refused for it. |
| `NoTouchingItsOwnConstraints` | Any IAM call on the user itself, its policies, or `OrganizationAccountAccessRole`. |
| `NoLongLivedFootholds` | New access keys, console passwords, SSH keys, identity providers, MFA devices, and rewriting a role's trust policy. |
| `TestIdentitiesAreTestIdentities` | Creating any role, user, policy or group not named `aws-nuke-testing-*` (service-linked roles excepted). |
| `NoAccountOrBilling` | The Organization, the account, billing, the alias, and CloudTrail. |
| `NoCommitmentsOrBigSpend` | Reservations, savings plans, Shield Advanced, domains, Marketplace, NAT gateways, fleets. |
| `OnlySmallInstances` | Any instance bigger than `t3.micro` / `t4g.micro`. |

None of the policies has been run through IAM Access Analyzer's validation yet.
Do that before attaching them.

### What static gives up

discobox ADR 26-12-04-798's `assume-role` mode mints a session per box, named
after it and tagged `discobox-box`/`discobox-project`, so CloudTrail says which box
made each call. With a static key every call is `discobox-aws-nuke`, and the box is
known only from discobox's own audit of the proxy. Moving to `assume-role` later is:

1. A role `discobox-aws-nuke-box` with the same two policies, trusting
   `discobox-aws-nuke` for `sts:AssumeRole`, `sts:TagSession` and
   `sts:SetSourceIdentity`, on condition that `aws:RequestTag/discobox-box` is
   present.
2. The user's own policies replaced by `sts:AssumeRole` (and the two others) on
   that role only.
3. `discobox secret update aws-static --mode assume-role --role-arn …`.

Nothing in guppi or the CLAUDE.md changes.

### What a box holds

Sentinels, not the key. The pool proxy checks the box's signature and re-signs
with a key derived for one day, region and service (ADR 798 §3), so a leaked
sentinel is useless outside the box. What 798 refuses, a test can't do: signed
streaming uploads, SigV4a (S3 Multi-Region Access Points), presigned URLs used
outside the box, and non-S3 request bodies over 16 MiB (`lambda:UpdateFunctionCode`
with an inline zip; upload it to S3 first).

ADR 798 has so far only met AWS's test vectors, the SDK's signer and a fake STS.
Its first real-AWS check is one hand-made box bound to `aws-static` running
`aws sts get-caller-identity` and `aws s3 ls`.

## Which boxes get it

`portfolios/lab.yaml`:

```yaml
repos:
  aws-nuke:
    grants:
      - stages: [implement, qa]
        secrets: {AWS_ACCESS_KEY_ID: aws-static}
        env: {AWS_REGION: us-east-1}
```

Bob writes and runs the tests (implement), and Mulder reproduces and checks
(qa). Not review: a reviewer runs the PR's code, and a box running code with the
key lends the account to whoever wrote that code. In the lab every PR is Bob's,
so that is only caution. On `oss`, where PRs come from outside, it is the rule:
the CLAUDE.md forbids running anyone else's integration test with the key, and a
grant there would need that enforced, not only written.

## The sweeper

`hack/aws-sandbox/sweeper.yaml` is aws-nuke over the sandbox, removing only
resources whose name contains `aws-nuke-testing-`. Run it daily, at an hour no
box is testing, as an admin of the account, not with the boxes' key. Read the dry run the first few times.
`RAMResourceShare` has no name to match and is excluded; a resource with only an
AWS-assigned ID is missed unless its test named or tagged it.
