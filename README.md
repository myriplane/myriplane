
# Myriplane

[![License](https://img.shields.io/:license-apache-blue.svg)](LICENSE)

*endless control planes*

## Overview

Myriplane is an open-source, **multi-tenant, multi-cluster Kubernetes control-plane manager**. It provides a unified interface to orchestrate, secure, and manage a fleet of physical Kubernetes clusters through a single central API — carving each cluster into isolated **virtual clusters (VCs)**, deploying workloads fleet-wide with a single declarative object, and enforcing network isolation across tenants using Cilium.

### Why Use Myriplane?

- **Centralized Management** — Manage all your clusters from a single control plane, reducing operational complexity.
- **Virtual Cluster Isolation** — Each tenant gets a lightweight, isolated Kubernetes control plane (VC) with its own kubeconfig.
- **Enhanced Security** — Leverage Cilium's advanced networking features and `CiliumClusterwideNetworkPolicy` to enforce strict inter-tenant network isolation.
- **Fleet-Wide Deployments** — Declare workloads once with a MetaDeployment and target them across any combination of clusters and VCs.
- **Scalability** — Add clusters and tenants independently as your infrastructure grows.
- **Cross-Cluster Tenancy** — Tenants can span multiple physical Kubernetes clusters seamlessly.

### Key Concepts

| Concept | Description |
|---|---|
| **Cluster** | A physical Kubernetes cluster registered with Myriplane. |
| **Virtual Cluster (VC)** | A lightweight, isolated Kubernetes control plane running inside a managed cluster. Each tenant gets its own kubeconfig. |
| **Tenant** | The primary auth/RBAC boundary. A tenant maps to one or more VCs across one or more clusters. |
| **MetaDeployment** | A fleet-wide workload descriptor. Targets specific clusters and VCs, and contains standard Kubernetes workload YAML. |
| **VCNP** | A Cilium-based (`CiliumClusterwideNetworkPolicy`) policy applied to a VC to enforce inter-tenant network isolation. |
| **Cilium** | A required CNI on every cluster. Provides network policy enforcement (VCNP) on managed clusters and powers Cilium Cluster Mesh for cross-cluster connectivity. |

## Requirements

**All clusters:**
- [Cilium](https://cilium.io) CNI

**Central (management) cluster:**
- [etcd](https://etcd.io)
- A storage class with dynamic PV provisioning *(e.g. [Longhorn](https://longhorn.io))*

**Each managed cluster:**
- A storage class with dynamic PV provisioning

> The virtual cluster stack (`vc-manager`, `vc-syncer`, `vn-agent`) is automatically deployed by Myriplane — no manual installation required.

## Architecture

`myriplane` is the central server that operators interact with — via `myrictl` or the API directly — to manage clusters, tenants, VCs, and workloads. When a cluster is registered, Myriplane deploys `myriagent` and the virtual cluster stack into the managed cluster. `myriagent` maintains a persistent bidirectional gRPC stream to `myriplane`, through which it receives and applies tasks via the in-cluster Kubernetes API — currently network policy updates (VCNP), with agent-based deployment delivery on the roadmap. MetaDeployments today reach managed clusters via direct kubeconfig access. Tenants are isolated at the network layer through VCNPs enforced by Cilium on each managed cluster, with Cilium Cluster Mesh providing cross-cluster connectivity.

### Components

**Myriplane core:**

- **`myriplane`** — The central server. Exposes a combined HTTPS + gRPC API (same TLS port), uses etcd as its primary data store, and drives VC/cluster/deployment reconciliation with leader-elected controllers.
- **`myriagent`** — A lightweight agent deployed by Myriplane into each managed cluster. Maintains a persistent bidirectional gRPC stream to receive tasks and applies them via the in-cluster Kubernetes API. Currently handles network policy updates (VCNP); agent-based fleet-wide deployment delivery is planned (deployments currently use direct kubeconfig access).
- **`myrictl`** — A `kubectl`-style CLI for managing all resources: registering clusters, creating tenants, applying MetaDeployments, exporting VC kubeconfigs, and more.

**Virtual cluster stack** (deployed per managed cluster):

- **`vc-manager`** — Manages the lifecycle of virtual clusters: provisioning their control-plane components and tracking their status.
- **`vc-syncer`** — Syncs Kubernetes resources (pods, services, etc.) bidirectionally between each virtual cluster control plane and the underlying managed cluster.
- **`vn-agent`** — Runs on each managed cluster node to handle virtual-cluster-specific networking, enabling correct pod DNS and service resolution inside the VC.

## Getting Started

### Quickstart (Local Compose)

This quickstart runs Myriplane and etcd locally with auto-generated TLS certs.

1. Ensure `myriplane.local` resolves to localhost:

```bash
echo "127.0.0.1 myriplane.local" | sudo tee -a /etc/hosts
```

2. Build binaries:

```bash
make local  # builds myrictl and myriplane binaries
sudo cp myrictl /usr/local/bin/
```

3. Start the stack:

```bash
docker compose up -d
```

4. Trust the local Myriplane CA on your host:

```bash
docker cp myriplane:/certs/ca.crt /tmp/myriplane-ca.crt
sudo cp /tmp/myriplane-ca.crt /usr/local/share/ca-certificates/myriplane-local-ca.crt
sudo update-ca-certificates
```

5. Verify TLS from terminal:

```bash
curl https://myriplane.local:443/
```

6. Initialize myrictl

```bash
myrictl init --api-url https://myriplane.local
```

7. Log in as admin

```bash
myrictl login admin
# Enter password: admin
```

### TLS Notes

- Certificates are auto-generated on startup. Trust the CA on your host as shown in step 4 above.
- If you delete the `certs` volume and regenerate, re-run the CA installation step.

## Using Myriplane

See [Usage Guide](docs/) for detailed instructions on registering clusters, creating tenants, and deploying workloads.

## Development Setup

See [DEVGUIDE.md](DEVGUIDE.md) for full instructions on setting up a local development environment.

## Acknowledgements

This software is based on results obtained from the project, "Research and Development Project of the Enhanced infrastructures for Post-5G Information and Communication Systems" (JPNP20017), commissioned by the New Energy and Industrial Technology Development Organization (NEDO).
