# Optional admin terminal operations

**The Core and Agent do not gain any new permissions.** The ordinary console
manifest does not grant writes. Only the HTTPS browser console supports admin
sessions. The local administrator opts in to each named workload action separately.
The console does not run kubectl, a shell or user-supplied patches.

## Read resources

Sign in with `clusterium login` and enter the key at the masked prompt. This
is a console credential, not a Kubernetes bearer token. Do not append it to a
shell command. See [console setup](README.md) for first installation and rotation.

The console's existing Pod inventory and on-demand Pod logs keep their existing
permissions. Additional namespaced lists use a valid admin session. For
example:

```text
kubectl get pods -n shop
kubectl get deployments -n shop
kubectl get services -n shop
kubectl get events -n shop
```

Each list returns up to 100 records. Services show up to 16 ports. Events show
a subset of namespaced workload and network object references, reason, type,
occurrence count and timestamp, never the message. This is a bounded sample,
not a complete event timeline. No Secret or ConfigMap content is read.

For each intended namespace, add it to `CONSOLE_NAMESPACES` and review the
following **example** Role and binding. Replace `shop` with that namespace
and adapt the console ServiceAccount subject if needed. This Role is in
addition to, not a replacement for, Pod/log access in the same namespace.

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata: {name: clusterium-console-summary, namespace: shop}
rules:
  - apiGroups: [""]
    resources: ["events", "services"]
    verbs: ["list"]
  - apiGroups: ["apps"]
    resources: ["deployments"]
    verbs: ["list"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata: {name: clusterium-console-summary, namespace: shop}
roleRef: {apiGroup: rbac.authorization.k8s.io, kind: Role, name: clusterium-console-summary}
subjects:
  - {kind: ServiceAccount, name: clusterium-private-console, namespace: clusterium}
```

## Enable one named action, only when needed

Leave both `CONSOLE_WRITE_DEPLOYMENTS` and `CONSOLE_WRITE_WORKLOADS` unset to
disable **all** writes. Only names listed in `CONSOLE_NAMESPACES` can be granted.
There are at most 64 distinct grants across the two variables, with no wildcards.

### Deployment restart or scale

`CONSOLE_WRITE_DEPLOYMENTS` accepts a comma-separated list of exact
`namespace/name:action` grants. Do not grant control of the console itself, privileged
workloads or system namespaces. The server rejects `kube-*` and the sample
`clusterium-private-console` name.

Example: `CONSOLE_WRITE_DEPLOYMENTS=shop/api:scale`. To enable restart as well,
add `,shop/api:restart` and grant the extra Role rule shown below. The list's
action flags reflect local grants; Kubernetes RBAC and admission still apply.
The sample below is *scale only*. Never apply it blindly with unrelated
namespace or target values.

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata: {name: clusterium-console-api-control, namespace: shop}
rules:
  - apiGroups: ["apps"]
    resources: ["deployments"]
    resourceNames: ["api"]
    verbs: ["get"]
  - apiGroups: ["apps"]
    resources: ["deployments/scale"]
    resourceNames: ["api"]
    verbs: ["update"]
  # Restart ONLY: review the caveat below, then optionally add:
  # - apiGroups: ["apps"]
  #   resources: ["deployments"]
  #   resourceNames: ["api"]
  #   verbs: ["patch"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata: {name: clusterium-console-api-control, namespace: shop}
roleRef: {apiGroup: rbac.authorization.k8s.io, kind: Role, name: clusterium-console-api-control}
subjects:
  - {kind: ServiceAccount, name: clusterium-private-console, namespace: clusterium}
```

For restart-only access omit the `deployments/scale` rule. Kubernetes RBAC
cannot restrict `patch` to a single field. The console generates only the
`kubectl.kubernetes.io/restartedAt` template annotation and conditional
metadata, but the optional restart permission is broader at the ServiceAccount
level. Restrict the named target with admission policy before enabling restart,
or keep restart disabled. Similarly, enforce any hard replica bounds at admission;
the console UI and backend allow only **1–10** replicas. Consider autoscalers
and GitOps reconciliation before manually scaling.

```text
kubectl scale deployment api --replicas=3 -n shop
kubectl rollout restart deployment/api -n shop
```

### StatefulSet restart only

Both a console grant **and** Kubernetes RBAC must be configured. An admin key
does not enable this command by itself. As an example, set
`CONSOLE_WRITE_WORKLOADS=shop/statefulset/db:restart` in the **private Console**
Deployment environment; include `shop` in `CONSOLE_NAMESPACES`. This does not
affect the separate Deployment grants. Review application readiness, storage
and the replacement order before opting in. Use an individual namespaced Role
and RoleBinding for each explicitly approved target, for example:

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: Role
metadata: {name: clusterium-console-db-restart, namespace: shop}
rules:
  - apiGroups: ["apps"]
    resources: ["statefulsets"]
    resourceNames: ["db"]
    verbs: ["get", "patch"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: RoleBinding
metadata: {name: clusterium-console-db-restart, namespace: shop}
roleRef: {apiGroup: rbac.authorization.k8s.io, kind: Role, name: clusterium-console-db-restart}
subjects:
  - {kind: ServiceAccount, name: clusterium-private-console, namespace: clusterium}
```

The normal install provides no StatefulSet patch grant. Restrict the named
target with admission policy before enabling this operation, since Kubernetes
RBAC cannot grant just one patch field. The console writes only the restart
annotation and checks identity and resource version. It rejects `OnDelete`
and partitioned `RollingUpdate` rather than implying the whole StatefulSet
will restart. StatefulSet scale, deletion and arbitrary patches are unsupported.

```text
kubectl rollout restart statefulset/db -n shop
```

### Confirm a change

Review kind, namespace, target and count before approving. A preview is not a
mutation. It is bound to the current admin session, workload kind, UID, resource
version and desired replica count. Confirm within 30 seconds. Only the
single-use confirmation, never a client patch, is accepted. Maximum 32 pending
confirmations. Changed objects, expired sessions and expired confirmations
require a fresh preview. The typed scale update and restart patch include
identity and revision preconditions. An accepted request is **not** proof
of a completed rollout. If interrupted or timed out, check actual workload
state before retrying; cancellation cannot reverse a request already accepted
by Kubernetes.

To disable actions, revoke the specific control RoleBinding and remove
the exact grant from `CONSOLE_WRITE_DEPLOYMENTS` or `CONSOLE_WRITE_WORKLOADS`
in the Console Deployment. No Kubernetes
changes are performed by the default quick start for this feature.
