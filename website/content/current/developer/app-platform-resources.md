---
title: "Adding App Platform Resources"
description: "Developer guide for implementing new Grafana App Platform (Kubernetes-style) resource types in GDG, including versioning, manifest-driven uploads, and the dual-path migration pattern."
weight: 63
---

## Overview

Grafana's App Platform exposes resources under `/apis/<group>/<version>/namespaces/<ns>/<resource>` using
Kubernetes-style APIs — dashboards (`dashboard.grafana.app/v2`), routing trees, time intervals, and
more resources as Grafana matures.

GDG has a shared infrastructure layer for all App Platform resources. You do not need to write
per-resource HTTP code, version discovery, or dispatch logic. This guide walks through the recipe for
adding a new resource type.

---

## Core Building Blocks

Before writing any resource-specific code, understand the four shared types that do the heavy lifting.

### `ResourceEnvelope[T]`

```go
// internal/domain/resource_envelope.go
type ResourceEnvelope[T any] struct {
    Resource      T      `json:"resource"`
    NestedPath    string `json:"nested_path,omitempty"`
    GdgApiVersion string `json:"gdg_api_version"`
}
```

Every App Platform resource written to disk is wrapped in this envelope.
`GdgApiVersion` records the `group/version` string at download time — it drives version resolution at
upload time. `T` is either a typed struct (preferred) or `map[string]any` for unstructured resources.

### `ResourceDescriptor`

```go
// internal/domain/resource_descriptor.go
type ResourceDescriptor struct {
    Group           string // e.g. "notifications.alerting.grafana.app"
    FallbackVersion string // used when server discovery fails, e.g. "v1beta1"
    ResourceName    string // plural K8s resource name, e.g. "routingtrees"
    Kind            string // e.g. "RoutingTree"
}
```

Declares the K8s API coordinates for a resource type. One per resource; registered as a package-level
`var` alongside the other domain constants.

### Generic K8s client factories

```go
// Returns a client using the server's preferred (discovered) version — use for reads.
func (b *Service) K8sResourceClient(desc domain.ResourceDescriptor) (dynamic.ResourceInterface, string, string, error)

// Returns a client for a specific version — use for uploads after ResolveAPIVersion.
func (b *Service) K8sResourceClientForVersion(desc domain.ResourceDescriptor, version string) (dynamic.ResourceInterface, string, string, error)
```

Both return `(client, namespace, apiVersion, error)`. The namespace is derived from the active org.

### `ResolveAPIVersion`

```go
func (b *Service) ResolveAPIVersion(desc domain.ResourceDescriptor, manifestVersion string) string
```

Given the `gdg_api_version` stored in a manifest file and the resource's descriptor, returns the best
version the server currently serves. Rules applied in order:

1. `manifestVersion` is empty (legacy file) → use server's preferred version.
2. `manifestVersion` is served → use it exactly.
3. `manifestVersion` is not served → find the highest-stability, highest-numbered version with the same
   major number and warn. Falls back to `desc.FallbackVersion` if discovery fails.

This means manifests downloaded against `v1beta1` continue to upload correctly even after the server
drops `v1beta1` in favour of `v1`.

---

## Recipe: Adding a New App Platform Resource

Use routing trees (`internal/domain/routing_tree.go` + `internal/adapter/grafana/alerting/routing_trees*.go`)
as the reference implementation.

### Step 1 — Domain constants and descriptor

Add the K8s API coordinates and a descriptor to the domain package:

```go
// internal/domain/my_resource.go

const (
    MyResourceGroup        = "myresource.grafana.app"
    MyResourceVersion      = "v1beta1"          // current stable version; discovery will override at runtime
    MyResourceResourceName = "myresources"       // plural, as returned by GET /apis
    MyResourceKind         = "MyResource"

    GdgMyResourceApiVersion = MyResourceGroup + "/" + MyResourceVersion
)
```

```go
// internal/domain/resource_descriptor.go — add alongside the existing descriptors

var MyResourceDescriptor = ResourceDescriptor{
    Group:           MyResourceGroup,
    FallbackVersion: MyResourceVersion,
    ResourceName:    MyResourceResourceName,
    Kind:            MyResourceKind,
}
```

### Step 2 — Domain wrapper type

Create a `*Gdg` wrapper that embeds `ResourceEnvelope`:

```go
// internal/domain/my_resource.go

type MyResourceGdg struct {
    ResourceEnvelope[map[string]any]
}

// Add any convenience accessors your adapter and CLI need.
func (m *MyResourceGdg) Name() string {
    // read from m.Resource["metadata"]["name"] etc.
}
```

If the resource spec has a stable, well-known schema, consider defining a typed struct for `T` instead
of `map[string]any` — see `DashboardResourceV2` in `internal/domain/dashboard_v2.go` as an example.

### Step 3 — Adapter: client helper

Create a `_client.go` file in your adapter package. The entire file is typically one function:

```go
// internal/adapter/grafana/<package>/my_resource_client.go

func (a *serviceImpl) myResourceClient() (dynamic.ResourceInterface, string, string, error) {
    return a.K8sResourceClient(domain.MyResourceDescriptor)
}
```

This is the client used for all **read** operations (list, download, delete), where you always want
the server's preferred version.

### Step 4 — Adapter: CRUD methods

Implement the CRUD methods your port interface requires. Follow the same structure as `timings.go` or
`routing_trees.go`:

**List / Download / Delete** — use `myResourceClient()` (preferred server version):

```go
func (a *serviceImpl) ListMyResources(name string) ([]*domain.MyResourceGdg, error) {
    client, _, apiVersion, err := a.myResourceClient()
    // ... list, map items into MyResourceGdg{Resource: item.Object, GdgApiVersion: apiVersion}
}
```

**Upload** — resolve the version from each file's manifest before building the client:

```go
func (a *serviceImpl) UploadMyResources(name string) ([]string, error) {
    // find files, unmarshal each into MyResourceGdg

    for _, file := range files {
        var gdg domain.MyResourceGdg
        json.Unmarshal(raw, &gdg)

        // Manifest-driven version resolution — the key difference from reads.
        resolvedVersion := a.ResolveAPIVersion(domain.MyResourceDescriptor, gdg.GdgApiVersion)
        client, ns, apiVersion, err := a.K8sResourceClientForVersion(domain.MyResourceDescriptor, resolvedVersion)

        obj := &unstructured.Unstructured{Object: gdg.Resource}
        obj.SetNamespace(ns)
        obj.SetAPIVersion(apiVersion)
        obj.SetKind(domain.MyResourceKind)
        obj.SetResourceVersion("")

        // upsert: Get → Create if 404, Update with resourceVersion if found
    }

    // Prune: use myResourceClient() (preferred version) for the server-side list
    pruneClient, _, _, _ := a.myResourceClient()
    // delete any server items not represented locally
}
```

### Step 5 — Port interface

Add your CRUD methods to the appropriate interface in `internal/ports/outbound/grafana_api.go` and
wire the implementation into `GrafanaService`.

### Step 6 — CLI command

Create a subcommand under `cli/backup/` following the pattern of `cli/backup/alerting_timings.go`.
Register it in the parent command.

### Step 7 — Tests

- Unit tests for CRUD using `httptest.Server` mocks (follow `timings_test.go` / `routing_trees_test.go`)
- Include at least one test for manifest-version resolution: provide a manifest with an outdated
  `gdg_api_version` and assert the upload uses the resolved (not the manifest) version. Use
  `versionCapturingServer` from `routing_trees_test.go` as a helper.

---

## Dual-Path Migration (Legacy → App Platform)

When a resource is currently served via the legacy OpenAPI (`/api/...`) and Grafana later adds an
App Platform API, GDG needs to handle both during the transition period.

The dashboard implementation (`internal/adapter/grafana/api/dashboard_service.go`) is the reference
for this pattern:

- `isV2Enabled()` checks whether the server version supports the new API.
- Every CRUD method routes to either the v1 (OpenAPI) or v2 (App Platform) implementation.
- On upload, files are partitioned by their `gdg_api_version` field — files with no envelope (legacy)
  go through the OpenAPI path; files with a `v2` envelope go through `K8sResourceClientForVersion`.
- The v1 path emits a warning encouraging re-download when it handles a file on a v2-capable server.

**This dual-path code is temporary scaffolding.** Once the legacy API is deprecated and all manifests
in the field have been re-downloaded against the App Platform API, the v1 branch and its helpers can
be removed. Keep the v1 path clearly isolated so this removal is mechanical.

For resources that have no existing legacy implementation in GDG, skip the dual-path entirely and
implement only the App Platform path.

---

## Existing Implementations — Reference

| Resource | Type | Location | Notes |
|---|---|---|---|
| Routing trees | K8s-only | `internal/adapter/grafana/alerting/routing_trees*.go` | Simplest; `map[string]any` resource |
| Time intervals | K8s-only | `internal/adapter/grafana/alerting/timings*.go` | Same pattern; `map[string]any` resource |
| Dashboards | Dual-path (v1 + v2) | `internal/adapter/grafana/api/dashboard*.go` | Typed spec via `grafana-foundation-sdk` |

---

## Version Discovery

You do not need to manage version discovery yourself. `K8sResourceClient` and `ResolveAPIVersion`
both call `DiscoverAPIGroup` internally, which queries `GET /apis` on the connected Grafana server
and caches the result.

The only place you interact with versions directly is in the upload loop, where you pass
`gdg.GdgApiVersion` (the value read from the file) to `ResolveAPIVersion`. Everything else is
handled by the shared infrastructure.
