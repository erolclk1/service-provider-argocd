[![REUSE status](https://api.reuse.software/badge/github.com/openmcp-project/service-provider-argocd)](https://api.reuse.software/info/github.com/openmcp-project/service-provider-argocd)

# service-provider-argocd

A service provider for managing [Argo CD](https://argo-cd.readthedocs.io/) deployments within a ManagedControlPlane environment. This provider enables GitOps capabilities by automatically installing and configuring Argo CD on managed control planes.

## Architecture Overview

Service Provider Argo CD runs on the platform cluster of an [Open Control Plane installation](https://openmcp-project.github.io/docs/operators/overview). It reconciles `ArgoCD` resources and installs [Argo CD](https://argo-cd.readthedocs.io/) onto the ManagedControlPlane of the requesting tenant using Flux (`OCIRepository` + `HelmRelease`).

```mermaid
flowchart LR

  subgraph PC[Platform Cluster]
    spargocd[Service Provider Argo CD]

    subgraph TN[Tenant Namespace]
      ocirepo([OCIRepository])
      helmrel([HelmRelease])
    end
  end

  subgraph OC[Onboarding Cluster]
    spapi([ArgoCD])
    mcpapi([ManagedControlPlane])

    spapi -- references --> mcpapi
  end

  subgraph mcp[ManagedControlPlane]
    subgraph AS[argocd namespace]
      argocdctrl[Argo CD Components]
    end
  end

  spargocd -- reconciles --> spapi
  spargocd -- creates --> ocirepo
  spargocd -- creates --> helmrel
  helmrel -- installs --> argocdctrl
  mcpapi -- represents --> mcp
```

## API Reference

### ArgoCD

The `ArgoCD` resource represents an Argo CD installation for a `ManagedControlPlane`.

```yaml
apiVersion: argocd.services.open-control-plane.io/v1alpha1
kind: ArgoCD
metadata:
  name: my-argocd
spec:
  version: "v3.1.0"
  # Enable/Disable Argo CD Vault Plugin
  vaultPlugin:
    enabled: false
  # Optional: expose the Argo CD server externally via a TLS-terminated
  # LoadBalancer (see "Exposure" below). Omit to keep Argo CD in-cluster only.
  exposure:
    host: argocd
    # Optional: restrict LoadBalancer access to these CIDR ranges.
    allowedIPs:
      - 203.0.113.0/24
  # Optional: additional Helm values merged below the operator-managed ones.
  values:
    server:
      replicas: 2
  # Optional: additional Helm values sourced from ConfigMaps or Secrets.
  valuesFrom:
    - kind: ConfigMap
      name: test-cm
    - kind: Secret
      name: test-secret
      optional: true
    - kind: ConfigMap
      name: test-cm-target-path
      valuesKey: custom-key
      targetPath: configs.cm.timeout\.reconciliation
      literal: true
```

| Field                    | Type   | Description                                                                           |
| ------------------------ | ------ | ------------------------------------------------------------------------------------- |
| `spec.version`           | string | The Argo CD version to install (e.g. `v3.5.4`). Its minor line must be offered by the `ProviderConfig`. The provider may update this field, see [Version update strategy](#version-update-strategy). |
| `spec.exposure`          | object | Optional external exposure of the Argo CD server. Its presence enables exposure.      |
| `spec.exposure.host`     | string | Sub-domain label (e.g. `argocd`) or a fully-qualified domain name. A bare label is completed with the shoot's root domain, derived from the MCP apiserver host. |
| `spec.exposure.allowedIPs` | array | Optional CIDR ranges allowed to reach the LoadBalancer. Empty means all sources. Invalid CIDRs are rejected. |
| `spec.vaultPlugin.enabled` | bool | Enable/Disable Argo CD Vault Plugin.                                                  |
| `status.endpoint`        | string | The externally reachable URL, published only once exposure is provisioned and ready.  |
| `status.deprecationNotice` | object | Set while the version line in use is deprecated: `deprecatedVersion` (e.g. `v3.5`) and `upgradeAfter` (the deadline for the automatic upgrade). |
| `spec.values`            | object | Optional inline Helm values merged below operator-managed values. |
| `spec.valuesFrom`        | array | Optional list of ConfigMaps or Secrets that supply Helm values. |
| `spec.valuesFrom[].kind` | string | Type of the referent. Must be `ConfigMap` or `Secret`. |
| `spec.valuesFrom[].name` | string | Name of the referent in the same namespace as the `ArgoCD` resource. |
| `spec.valuesFrom[].valuesKey` | string | Data key inside the referent. Defaults to `values.yaml`. |
| `spec.valuesFrom[].targetPath` | string | The YAML dot notation path at which the value should be merged. Dots in key names can be escaped with `\.` (e.g. `configs.cm.timeout\.reconciliation`). |
| `spec.valuesFrom[].literal` | bool | When `true`, the value is stored verbatim (bypasses Helm `--set` parser). Has no effect when `targetPath` is empty. Defaults to `false`. |
| `spec.valuesFrom[].optional` | bool | When `true`, a missing ConfigMap or Secret reference is silently ignored instead of causing an error. Defaults to `false`. |

Merge order of `spec.values` and `spec.valuesFrom` (lowest to highest priority):
1. `spec.valuesFrom` entries **without** `targetPath`
2. `spec.values`
3. `spec.valuesFrom` entries **with** `targetPath`
4. operator values from `ProviderConfig`

### ProviderConfig

The `ProviderConfig` resource configures the versions of Argo CD that the service provider supports and their deployment artifacts.

```yaml
apiVersion: argocd.services.open-control-plane.io/v1alpha1
kind: ProviderConfig
metadata:
  name: argocd
spec:
  # Optional: reconcile interval to prevent drift of managed resources.
  pollInterval: 1m
  # Optional: landscape-wide policy applied when a tenant requests exposure.
  exposure:
    dnsClass: garden
    dnsTTL: 3600
    certPurpose: managed
  # Optional: Use the open-source distributions instead of an enterprise build.
  openSource: true
  # Enable or Disable Argo CD Vault Plugin.
  vaultPlugin:
    enabled: true
    registry: "alpine"
    tag: "3.17"
  # Optional: install the Stakater Reloader addon alongside Argo CD so
  # argocd-server restarts when its managed TLS certificate rotates.
  reloader:
    chartVersion: "2.2.12"
    # Optional: OCI registry URL of the Reloader Helm chart.
    chartUrl: "oci://ghcr.io/stakater/charts/reloader"
  versions:
    - version: "v3.1.0"
      chartVersion: "8.1.0"
      # Optional: OCI registry URL of the Argo CD Helm chart.
      chartUrl: "oci://ghcr.io/argoproj/argo-helm/argo-cd"
      # Optional: Secret for a private chart registry (must exist in the controller namespace).
      chartPullSecret: artifactory
      # Custom Helm values passed to the managed HelmRelease.
      # Required when spec.vaultPlugin.enabled is true: both
      # global.image.repository and global.image.tag must be set.
      values:
        global:
          image:
            repository: quay.io/argoproj/argocd
            tag: v3.5.4
          # Secrets listed here must already exist in the service provider's own
          # namespace (same namespace the service-provider-argocd Pod runs in,
          # e.g. openmcp-system). The controller copies them from there into the
          # ArgoCD namespace on each tenant's ManagedControlPlane, and keeps them
          # in sync / removes them again on ArgoCD deletion.
          imagePullSecrets:
            - name: artifactory
```

| Field                             | Type     | Description                                                              |
| --------------------------------- | -------- | ------------------------------------------------------------------------ |
| `spec.pollInterval`               | duration | How often to reconcile managed resources to prevent drift (default: `1m`).|
| `spec.exposure`                   | object   | Landscape-wide exposure policy applied when a tenant opts in.            |
| `spec.exposure.dnsClass`          | string   | Gardener DNS class for managed records (default: `garden`).             |
| `spec.exposure.dnsTTL`            | integer  | TTL in seconds for managed DNS records (default: `3600`).               |
| `spec.exposure.certPurpose`       | string   | Value of the `cert.gardener.cloud/purpose` annotation (default: `managed`). |
| `spec.reloader`                   | object   | Optional Stakater Reloader addon. When unset, Reloader is not installed. |
| `spec.reloader.chartVersion`      | string   | OCI tag of the Reloader Helm chart to install (required when set).       |
| `spec.reloader.chartUrl`          | string   | OCI registry URL for the Reloader chart (default: Stakater public chart).|
| `spec.reloader.chartPullSecret`   | string   | Secret name for chart registry authentication.                           |
| `spec.openSource`                 | bool     | Controls which AVP to deploy. When `true`, the open-source AVP config is used (binaries, images from public sources). When `false`, the internal bundle is used, which requires `spec.vaultPlugin.registry` and `spec.vaultPlugin.tag` whenever `spec.vaultPlugin.enabled` is `true`. |
| `spec.reloader.values`            | object   | Custom Helm values for the Reloader deployment.                          |
| `spec.vaultPlugin.enabled`        | bool     | Enable/Disable AVP. When `true`, each `spec.versions[].values` **must** set `global.image.repository` and `global.image.tag`. |
| `spec.vaultPlugin.registry`       | string   | Registry with specified repository in which AVP docker image lives.      |
| `spec.vaultPlugin.tag`            | string   | AVP docker image tag.                                                    |
| `spec.versions`                   | array    | The Argo CD versions that can be installed.                              |
| `spec.versions[].version`         | string   | Argo CD version that maps to `ArgoCD.spec.version`.                      |
| `spec.versions[].chartVersion`    | string   | Helm chart version to install.                                          |
| `spec.versions[].chartUrl`        | string   | OCI registry URL for the Helm chart.                                    |
| `spec.versions[].chartPullSecret` | string   | Secret name for chart registry authentication.                          |
| `spec.versions[].values`          | object   | Custom Helm values for the Argo CD deployment.                          |
| `spec.versions[].deprecated`      | bool     | Marks the version's minor line as no longer supported (default: `false`). All entries of the same minor line must use the same value. See [Version update strategy](#version-update-strategy). |

For private chart registries, set `spec.versions[].chartPullSecret` to a Secret in the controller namespace; it is referenced by the Flux `OCIRepository` to pull the chart. Image locations and image pull secrets can be adjusted via `spec.versions[].values`, which are passed directly to the managed `HelmRelease`.

## Version update strategy

The provider keeps running Argo CD instances on supported versions. The operator decides which versions are offered and when a version line is retired. The provider applies that decision to every tenant.

| Rule | What happens |
| ---- | ------------ |
| Patch versions are updated automatically. | The provider installs the newest patch that the `ProviderConfig` lists for the tenant's minor line and writes it into `spec.version`, e.g. `v3.5.4` becomes `v3.5.6`. It never installs a lower patch. |
| Minor versions are not updated automatically while they are supported. | A newer minor in the `ProviderConfig` alone changes nothing. |
| Tenants are notified when their version is no longer supported. | When the operator sets `deprecated: true` on a minor line, each tenant on that line gets a permanent banner in the Argo CD UI and one calendar month to update. |
| At the end of that month the instance is upgraded. | The provider moves the instance to the closest higher minor line that is still supported (this may be a new major version, e.g. `v3.x` to `v4.0`), using its newest patch, and writes it into `spec.version`. It never downgrades. |

Version strings such as `v3.5.4` are compared as `MAJOR.MINOR.PATCH`; the `v` prefix is optional. Other strings (e.g. `v3.5.4-rc1`) only match exactly and are never chosen automatically.

### Operator process

1. Add a new version to `spec.versions`. For a new patch, add it (or replace the old patch); tenants on that minor line move to it on the next reconcile.
2. To retire a minor line, set `deprecated: true` on **all** of its entries. Inconsistent entries are rejected with `InvalidProviderConfig`.
3. Before tenants' deadlines, make sure a higher supported minor line is offered. Otherwise the upgrade is blocked (see below).
4. Keep the deprecated entries and their artifacts available until all tenants have moved.
5. To cancel a retirement, remove the flag. The banner, the deadline and the pending upgrade are cancelled. An upgrade that already happened is not undone. Setting the flag again starts a new month.

```yaml
spec:
  versions:
    - version: v3.5.6
      chartVersion: "10.4.2"
      deprecated: true
    - version: v3.6.2
      chartVersion: "11.0.1"
```

### Tenant process

1. While your version line is deprecated, the Argo CD UI shows a banner with the deadline, `status.deprecationNotice.upgradeAfter` holds the deadline, and the `Ready` condition has reason `VersionDeprecated`.
2. Update `spec.version` to a supported version before the deadline. Review the upstream upgrade notes first, especially for a new major version.
3. If you do nothing, the provider upgrades the instance at the deadline and writes the new version into `spec.version`.

The deadline is one calendar month after the provider first noticed the deprecation, in UTC (e.g. January 31 becomes February 28). It is stored per tenant and survives provider restarts. Recreating the `ArgoCD` resource starts a new month.

If the `ArgoCD` resource is managed by GitOps, also update `spec.version` in Git. Otherwise GitOps restores the old value. After an automatic upgrade, the provider keeps the expired deadline, so a restored old version is upgraded again at once instead of getting a new month. The provider patches only `spec.version` and never overwrites a concurrent change.

### Status reasons

| `Ready` reason | Meaning |
| -------------- | ------- |
| `VersionDeprecated` | Ready. The version line is deprecated; update before the deadline in the message. |
| `UpgradeBlocked` | Ready. The deadline has passed, but no supported higher version is offered. The instance keeps running and the banner stays until the operator offers a target. |
| `UpgradeFailed` | Failed. Flux could not complete the upgrade and rolled back to the previous version after its retries. `spec.version` keeps the target. The `ArgoCD` resource is never deleted because of this. |
| `InvalidVersion` | Failed. The requested minor line is not offered. A running instance is left unchanged. |
| `InvalidProviderConfig` | Failed. Entries of the same minor line disagree on `deprecated`. |

After `UpgradeFailed`, the operator fixes the cause (chart, values or credentials) and asks Flux to retry, for example with `flux reconcile helmrelease argocd -n <tenant-namespace> --reset`. Publishing a newer patch also makes Flux retry. Image pull secrets of the previous version are kept until the new version is ready, so a rollback can still pull its images.

## API Stability

All CRDs in this project are currently at **`v1alpha1`**. Alpha APIs carry no compatibility guarantee: fields may be renamed, removed, or restructured between releases without a deprecation cycle. Consumers should not depend on the schema remaining stable.

### Change policy by maturity level

| Version | Breaking changes allowed? | Deprecation cycle required? |
| ------- | :----------------------: | :-------------------------: |
| `v1alpha1` | Yes | No |
| `v1beta1` | Yes, with notice | Yes — at least one minor release of parallel support |
| `v1` (GA) | No | N/A — only additive changes |

### Promotion criteria

A CRD is promoted from `v1alpha1` to `v1beta1` when:
- The schema has been stable across several releases with no removals or renames.
- External consumers (outside this repository) are depending on the resource in production.

### Multi-version support

`v1alpha1` is the designated **conversion hub**. If a future version is added, its types will implement `ConvertTo(*v1alpha1.X)` / `ConvertFrom(*v1alpha1.X)` (hub-and-spoke pattern), and a conversion webhook will be introduced at that point. No changes to `v1alpha1` types will be needed when that happens.

## Getting Started

### Prerequisites

- Go 1.21+
- [Task](https://taskfile.dev/) (task runner)
- Docker (for building images)
- Access to an Open Control Plane environment

### Running End-to-End Tests

```bash
task test-e2e
```

This uses the [openmcp-testing](https://github.com/openmcp-project/openmcp-testing) framework to spin up a full test environment.

## Development Tasks

| Command                     | Description                              |
| --------------------------- | ---------------------------------------- |
| `task build`                | Build the binary                         |
| `task build:img:build-test` | Build the container image                |
| `task test`                 | Run unit tests                           |
| `task test-e2e`             | Run end-to-end tests                     |
| `task generate`             | Generate CRDs and code after API changes |
| `task validate`             | Run linters and formatters               |


## Quality Criteria

<!-- Update the tier badge and tick each criterion as you implement it. See https://open-control-plane.io/developers/serviceprovider/quality-criteria for definitions. -->

[![Quality: Experimental](https://img.shields.io/badge/Quality-Experimental-e69138?style=flat-square&labelColor=555)](https://open-control-plane.io/developers/serviceprovider/quality-criteria)

| Criterion                         | Status  | Notes |
| --------------------------------- | :----:  | ----- |
| Deletion behaviour                |   ✅    |       |
| Status reporting & error messages |   ✅    |       |
| Operation annotations             |   ✅    |       |
| API stability policy              |   ✅    | v1alpha1 hub declared; policy documented in README |
| Custom CA support                 |   ✅    | `spec.caBundleSecret` syncs the CA into tenant namespaces and injects it into Flux OCIRepositories and ArgoCD's trusted-certificate Helm values |
| Release artifacts (image + OCM)   |   ✅    |       |
| Testing                           |   ✅    | Full lifecycle tested via openmcp-testing framework (e2e tests) and validated on Gardener clusters |
| Ownership and maintenance docs    |   ✅    | Maintainers listed in `.github/CODEOWNERS`; contribution and issue reporting documented in README |

See the [OpenControlPlane Quality Criteria](https://open-control-plane.io/developers/serviceprovider/quality-criteria) for definitions.

## Support, Feedback, Contributing

This project is open to feature requests/suggestions, bug reports etc. via [GitHub issues](https://github.com/openmcp-project/service-provider-argocd/issues). Contribution and feedback are encouraged and always welcome. For more information about how to contribute, the project structure, as well as additional contribution information, see our [Contribution Guidelines](https://github.com/openmcp-project/.github/blob/main/CONTRIBUTING.md).

## Security / Disclosure

If you find any bug that may be a security problem, please follow our instructions at [in our security policy](https://github.com/openmcp-project/service-provider-argocd/security/policy) on how to report it. Please do not create GitHub issues for security-related doubts or problems.

## Code of Conduct

We as members, contributors, and leaders pledge to make participation in our community a harassment-free experience for everyone. By participating in this project, you agree to abide by its [Code of Conduct](https://github.com/openmcp-project/.github/blob/main/CODE_OF_CONDUCT.md) at all times.

## Licensing

Copyright OpenControlPlane contributors. Please see our [LICENSE](LICENSE) for copyright and license information. Detailed information including third-party components and their licensing/copyright information is available [via the REUSE tool](https://api.reuse.software/info/github.com/openmcp-project/service-provider-argocd).

---

<p align="center">
  <a href="https://apeirora.eu/content/projects/">
    <img alt="BMWK-EU funding logo" src="https://apeirora.eu/assets/img/BMWK-EU.png" width="300"/>
  </a>
</p>

<p align="center">
  OpenControlPlane is part of <a href="https://apeirora.eu/content/projects/">ApeiroRA</a>, an EU Important Project of Common European Interest (IPCEI-CIS).
</p>

<p align="center">
  Copyright Linux Foundation Europe. For web site terms of use, trademark policy and other project policies please see <a href="https://linuxfoundation.eu/en/policies">https://linuxfoundation.eu/en/policies</a>.
</p>
