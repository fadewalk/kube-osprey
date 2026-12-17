# kube-osprey

![Version: 0.16.0](https://img.shields.io/badge/Version-0.16.0-informational?style=flat-square) ![Type: application](https://img.shields.io/badge/Type-application-informational?style=flat-square) ![AppVersion: v0.16.0](https://img.shields.io/badge/AppVersion-v0.16.0-informational?style=flat-square)

A Helm chart for KubeOsprey, a multi-cluster Kubernetes console.

## Installation

### Install from OCI registry

```bash
# Install in kube-system namespace (recommended)
helm install kube-osprey oci://ghcr.io/fadewalk/charts/kube-osprey -n kube-system

# Or install in custom namespace
helm install kube-osprey oci://ghcr.io/fadewalk/charts/kube-osprey -n my-namespace --create-namespace
```

### Upgrade Chart

```bash
helm upgrade kube-osprey oci://ghcr.io/fadewalk/charts/kube-osprey -n kube-system
```

### Uninstall Chart

```bash
helm uninstall kube-osprey -n kube-system
```

## Chart Values

See [values.yaml](./values.yaml) for the full list of configurable values, including the
image repository (`ghcr.io/fadewalk/kube-osprey`), ingress, and kubeconfig sources.

Note: the chart version and app version are stamped automatically from the release tag
by the release workflow; do not bump `Chart.yaml` by hand for releases.
