---
title: "Version 0.10"
description: "Release notes for GDG v0.10, including 12-factor config compliance: environment variables now take precedence over secure auth files."
date: 2026-10-30T00:00:00
draft: false
images: [ ]
weight: 1
toc: true
---

## Release Notes for v0.10.0

**Release Date: 12/03/2026**


### Fixes:
  - bug: v2 upload dashboard did not replace existing dashboards.

### New Features

 - Adding GSM Lookup Plugin (#636)
 - Migrating to versioned docs (#645)
 - feat: centralize http client and unified logging transport (#646)
 - feat: fixing env vars precedence over secure auth file (#654)

### Breaking Changes

#### Alerting:

The alerting API has been going through some aggressive changes and they are rapidly changing. To keep up with all the
features they are adding, gdg will focus mainly on the new K8s style API which may or may not be supported by your version of
grafana.


  - Contact points are using a different payload pattern. Do a new download to update the format.
  - Policy has been replaced with routing tree and added support for multiple trees.
  - mute-timing format has changed as well



#### Config changes, http logging
http logging has been replaced by a more standard logging pattern. The change
introduced a config change outlined below.

Legacy pattern below has been replaced ...
```yaml
global:
  debug: false
  ignore_ssl_errors: true
  retry_count: 1
  retry_delay: 1s
```

with the following pattern:

```yaml
global:
  logging:
    verbose: false
    http_traffic:
      headers: false
      body: false


```

#### Environment Variables Now Take Precedence Over Secure Auth Files

GDG now follows [12-factor app](https://12factor.net/config) configuration
principles. Environment variables always win over values stored in secure auth
files, on a per-field basis.

##### Grafana Authentication

Previously, `GDG_CONTEXTS__<CTX>__TOKEN` and `GDG_CONTEXTS__<CTX>__PASSWORD`
were only consulted when the secure auth file (`auth_<context>.yaml`) was
missing or unreadable. From v0.10.0 onward, they are **always** evaluated and
take precedence over the file.

Field-level merging applies: if you set only `TOKEN` via env, the `PASSWORD`
from the file still fills in, and vice-versa.

**Old precedence (≤ 0.9.x):**
1. Secure auth file (`auth_<context>.yaml`)
2. Env vars (`GDG_CONTEXTS__<CTX>__TOKEN` / `PASSWORD`) — only checked on file failure
3. Anonymous access

**New precedence (≥ 0.10.0):**
1. Env vars (`GDG_CONTEXTS__<CTX>__TOKEN` / `PASSWORD`) — always checked, always win
2. Secure auth file (`auth_<context>.yaml`)
3. Anonymous access

**Migration:** If you have auth files in your deployment *and* env vars set,
the env vars will now win. Ensure your env vars contain the credentials you
intend to use, or unset them to fall back to the file.

##### Cloud / S3 Storage Authentication

GDG now exposes standard GDG-namespaced environment variables for overriding
custom S3-compatible storage credentials:

```
GDG_STORAGE_ENGINE__<STORAGE_NAME>__ACCESS_ID=myaccesskey
GDG_STORAGE_ENGINE__<STORAGE_NAME>__SECRET_KEY=mysecretkey
```

For example, for a storage configuration named `super_cloud`:

```bash
export GDG_STORAGE_ENGINE__SUPER_CLOUD__ACCESS_ID=myaccesskey
export GDG_STORAGE_ENGINE__SUPER_CLOUD__SECRET_KEY=mysecretkey
```

These env vars follow the same precedence rule: they win over the secure cloud
auth file (`s3_<storage>.yaml`) on a per-field basis.

Per cloud provides ENV keys like AWS_SECRET Keys are untouched, but they may conflict with GDG's behavior. its recommend
to unset them to avoid client confusion.

### chores, non-user facing

- Disable Enterprise test for external contributors (#637)
- tech: Refactoring for go1.27 and filter updates (#600)
- Switching from minio to pgsty/silo fork (#644)
- Adding AI policy to contributing.md guide. (#648)
- chore: fixing pnpm build
- chore: cleanup k8s and http client behavior (#662)
