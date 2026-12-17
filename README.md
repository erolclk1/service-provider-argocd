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
| `spec.version`           | string | The Argo CD version to install. Must match a version defined in the `ProviderConfig`, usually a minor line such as `v3.5`. The provider may update this field when the version reaches its end of life, see [Version update strategy](#version-update-strategy). |
| `spec.exposure`          | object | Optional external exposure of the Argo CD server. Its presence enables exposure.      |
| `spec.exposure.host`     | string | Sub-domain label (e.g. `argocd`) or a fully-qualified domain name. A bare label is completed with the shoot's root domain, derived from the MCP apiserver host. |
| `spec.exposure.allowedIPs` | array | Optional CIDR ranges allowed to reach the LoadBalancer. Empty means all sources. Invalid CIDRs are rejected. |
| `spec.vaultPlugin.enabled` | bool | Enable/Disable Argo CD Vault Plugin.                                                  |
| `status.endpoint`        | string | The externally reachable URL, published only once exposure is provisioned and ready.  |
| `status.version`         | string | The Argo CD version that is running (the image tag of the selected `ProviderConfig` version, e.g. `v3.5.6`). Set once the release is ready; it keeps its value while an upgrade is in progress or has failed. |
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
| `spec.versions[].endOfLife`       | string   | Optional end-of-life date of the version, format `dd.mm.yyyy` (e.g. `15.01.2027`). See [Version update strategy](#version-update-strategy). |

For private chart registries, set `spec.versions[].chartPullSecret` to a Secret in the controller namespace; it is referenced by the Flux `OCIRepository` to pull the chart. Image locations and image pull secrets can be adjusted via `spec.versions[].values`, which are passed directly to the managed `HelmRelease`.

## Version update strategy

The operator offers Argo CD **minor lines** such as `v3.5` in the `ProviderConfig`. Tenants ask for a line (`spec.version: v3.5`). The operator ships patch updates by changing the entry; the provider moves tenants to a newer line only when the old one reaches its end of life.

| Rule | What happens |
| ---- | ------------ |
| Patch versions are updated by the operator. | The entry `v3.5` carries `chartVersion` and `values.global.image.tag` (e.g. `v3.5.6`). Changing them updates every tenant on `v3.5` through Flux. `spec.version` stays `v3.5`; the running version is shown in `status.version`. |
| Minor versions are not updated automatically before their end of life. | A newer line in the `ProviderConfig` alone changes nothing. |
| Tenants are notified before the end of life. | When the operator sets `endOfLife` on a line, every tenant on that line sees a permanent banner with the date in the Argo CD UI. |
| From the end-of-life date on, the instance is upgraded. | From 00:00 UTC on that date, the provider moves the instance to the lowest higher line **without** an `endOfLife` date (this may be a new major version) and writes it into `spec.version`. It never downgrades. |

Only versions of the form `vMAJOR.MINOR` (the `v` is optional) are moved automatically. Other strings, for example a full version such as `v3.5.4`, still work as exact matches and show the banner, but they are never chosen as an upgrade target and never moved. Use one entry per minor line.

### Operator process

1. **New patch:** edit the entry of the line: set the new `chartVersion` and the new `values.global.image.tag` (e.g. `v3.5.2`) together. Tenants on that line move to it on the next reconcile.
2. **Faulty patch:** put the previous `chartVersion` and image tag back into the entry. Flux rolls the release back.
3. **End of life:** set `endOfLife: "dd.mm.yyyy"` on the entry of the line. Choose the date to give tenants enough time (e.g. one month or more).
4. Before the date, make sure a higher line **without** an `endOfLife` date is offered. Otherwise the upgrade is blocked: the instance keeps running on its version and the banner stays.
5. Keep the entry of the ending line until all tenants have moved. Deleting it does not move anyone: tenants still on that line get `InvalidVersion` and keep running.
6. To cancel, remove the date. The banner disappears and no upgrade happens. An upgrade that already happened is not undone.

```yaml
spec:
  versions:
    - version: v3.5
      chartVersion: "10.4.0"
      endOfLife: "15.01.2027"
      values:
        global:
          image:
            repository: quay.io/argoproj/argocd
            tag: v3.5.4
    - version: v3.6
      chartVersion: "10.18.4"
      values:
        global:
          image:
            repository: quay.io/argoproj/argocd
            tag: v3.6.2
```

When the vault plugin is enabled, the plugin sidecars use `values.global.image.tag` as image tag, so it is required on every entry. Without it the tenant's `ArgoCD` resource fails with `InstallFailed` and a message naming `global.image.tag`.

### Tenant process

1. When your version has an end-of-life date, the Argo CD UI shows a banner with the date.
2. Update `spec.version` to a supported version before that date. Review the upstream upgrade notes first, especially for a new major version.
3. If you do nothing, the provider upgrades the instance on that date and writes the new version into `spec.version`.

The date is the same for all tenants and nothing is stored per tenant. A new instance created on an ending line before the date runs normally with the banner; after the date it is installed directly on the successor.

The provider only writes `spec.version` for this end-of-life move. If the `ArgoCD` resource is managed by GitOps, also update `spec.version` in Git. After the date, a restored old line is upgraded again at once, so Git and the provider keep overwriting `spec.version` until Git is updated; the running instance stays on the successor. The provider patches only `spec.version` and never overwrites a concurrent change.

### Status reasons

| `Ready` reason | Meaning |
| -------------- | ------- |
| `UpgradeFailed` | Failed. Flux could not complete the upgrade and rolled back to the previous version after its retries. `status.version` keeps the running version. The `ArgoCD` resource is never deleted because of this. |
| `InstallFailed` | Failed. Flux could not complete the first install after its retries, or the Helm values could not be built (for example a missing `global.image.tag` with the vault plugin enabled). |
| `InvalidVersion` | Failed. The requested version is not offered. A running instance is left unchanged. |
| `InvalidProviderConfig` | Failed. An `endOfLife` value is not a valid date. The CRD rejects impossible dates such as `31.02.2027` when the `ProviderConfig` is applied, so this only happens if the CRD validation was bypassed. |

After `UpgradeFailed`, the operator fixes the cause (chart, values or credentials) or puts the previous patch back into the entry; a changed entry makes Flux retry. Without a change, ask Flux to retry, for example with `flux reconcile helmrelease argocd -n <tenant-namespace> --reset`. Image pull secrets of the previous version are kept until the new version is ready, so a rollback can still pull its images.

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
