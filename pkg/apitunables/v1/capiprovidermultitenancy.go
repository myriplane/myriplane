// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package v1

// These are CRDs needed to use the VirtualCluster API
// See https://github.com/myriplane/cluster-api-provider-nested (branch: main)
// for more information.

const CRD_MULTITENANCY_CLUSTERVERSION = `
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  annotations:
    controller-gen.kubebuilder.io/version: v0.4.1
  creationTimestamp: null
  name: clusterversions.tenancy.x-k8s.io
spec:
  group: tenancy.x-k8s.io
  names:
    kind: ClusterVersion
    listKind: ClusterVersionList
    plural: clusterversions
    shortNames:
    - cv
    singular: clusterversion
  scope: Cluster
  versions:
  - name: v1alpha1
    schema:
      openAPIV3Schema:
        type: object
        x-kubernetes-preserve-unknown-fields: true
    served: true
    storage: true
status:
  acceptedNames:
    kind: ""
    plural: ""
  conditions: []
  storedVersions: []
`

const CRD_MULTITENANCY_VIRTUALCLUSTER = `
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  annotations:
    controller-gen.kubebuilder.io/version: v0.5.0
  creationTimestamp: null
  name: virtualclusters.tenancy.x-k8s.io
spec:
  group: tenancy.x-k8s.io
  names:
    kind: VirtualCluster
    listKind: VirtualClusterList
    plural: virtualclusters
    shortNames:
    - vc
    singular: virtualcluster
  scope: Namespaced
  versions:
  - additionalPrinterColumns:
    - jsonPath: .metadata.creationTimestamp
      name: Age
      type: date
    - jsonPath: .status.phase
      name: Phase
      type: string
    - jsonPath: .spec.clusterVersionName
      name: ClusterVersion
      type: string
    - jsonPath: .status.clusterNamespace
      name: ClusterNamespace
      priority: 1
      type: string
    - jsonPath: .status.clusterNamespace
      name: TenantName
      priority: 2
      type: string
    name: v1alpha1
    schema:
      openAPIV3Schema:
        properties:
          apiVersion:
            type: string
          kind:
            type: string
          metadata:
            type: object
          spec:
            properties:
              clusterDomain:
                type: string
              clusterVersionName:
                type: string
              opaqueMetaPrefixes:
                items:
                  type: string
                type: array
              pkiExpireDays:
                format: int64
                type: integer
              serviceCidr:
                type: string
              transparentMetaPrefixes:
                items:
                  type: string
                type: array
              tenantName:
                type: string
            required:
            - clusterVersionName
            type: object
          status:
            properties:
              clusterNamespace:
                type: string
              conditions:
                items:
                  properties:
                    lastTransitionTime:
                      format: date-time
                      type: string
                    message:
                      type: string
                    reason:
                      type: string
                    status:
                      type: string
                  required:
                  - status
                  type: object
                type: array
              message:
                type: string
              phase:
                type: string
              reason:
                type: string
            required:
            - phase
            type: object
        type: object
    served: true
    storage: true
status:
  acceptedNames:
    kind: ""
    plural: ""
  conditions: []
  storedVersions: []
`

const MULTITENANCY_COMPONENTS = `
apiVersion: v1
kind: Namespace
metadata:
  name: vc-manager
---
apiVersion: v1
kind: Secret
metadata:
  name: myrireg-pull-secret
  namespace: vc-manager
type: kubernetes.io/dockerconfigjson
data:
  .dockerconfigjson: {{MYRIREGISTRY_CREDENTIALS}}
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  creationTimestamp: null
  name: vc-manager-role
rules:
- apiGroups:
  - certificates.k8s.io
  resources:
  - signers
  resourceNames:
  # Support legacy versions, before signerName was added
  - kubernetes.io/legacy-unknown
  verbs:
  - approve
- apiGroups:
  - certificates.k8s.io
  resources:
  - certificatesigningrequests
  - certificatesigningrequests/approval
  verbs:
  - get
  - list
  - watch
  - create
  - update
  - patch
  - delete
- apiGroups:
  - tenancy.x-k8s.io
  resources:
  - clusterversions
  verbs:
  - get
  - list
  - watch
  - create
  - update
  - patch
  - delete
- apiGroups:
  - tenancy.x-k8s.io
  resources:
  - clusterversions/status
  verbs:
  - get
  - update
  - patch
- apiGroups:
  - apps
  resources:
  - statefulsets
  verbs:
  - get
  - list
  - watch
  - create
  - update
  - patch
  - delete
- apiGroups:
  - apps
  resources:
  - statefulsets/status
  verbs:
  - get
  - update
  - patch
- apiGroups:
  - ""
  resources:
  - services
  - events
  verbs:
  - get
  - list
  - watch
  - create
  - update
  - patch
  - delete
- apiGroups:
  - ""
  resources:
  - services/status
  verbs:
  - get
  - update
  - patch
- apiGroups:
  - ""
  resources:
  - secrets
  verbs:
  - get
  - list
  - watch
  - create
  - update
  - patch
  - delete
- apiGroups:
  - ""
  resources:
  - secrets/status
  verbs:
  - get
  - update
  - patch
- apiGroups:
  - ""
  resources:
  - configmaps
  verbs:
  - get
  - list
  - watch
  - create
  - update
  - patch
  - delete
- apiGroups:
  - ""
  resources:
  - configmaps/status
  verbs:
  - get
  - update
  - patch
- apiGroups:
  - ""
  resources:
  - namespaces
  verbs:
  - get
  - list
  - watch
  - create
  - update
  - patch
  - delete
- apiGroups:
  - tenancy.x-k8s.io
  resources:
  - virtualclusters
  verbs:
  - get
  - list
  - watch
  - create
  - update
  - patch
  - delete
- apiGroups:
  - tenancy.x-k8s.io
  resources:
  - virtualclusters/status
  verbs:
  - get
  - update
  - patch
- apiGroups:
  - tenancy.x-k8s.io
  resources:
  - clusterversions
  verbs:
  - get
  - list
  - watch
- apiGroups:
  - tenancy.x-k8s.io
  resources:
  - clusterversions/status
  verbs:
  - get
- apiGroups:
  - admissionregistration.k8s.io
  resources:
  - mutatingwebhookconfigurations
  - validatingwebhookconfigurations
  verbs:
  - get
  - list
  - watch
  - create
  - update
  - patch
  - delete
- apiGroups:
  - coordination.k8s.io
  resources:
  - leases
  verbs:
  - get
  - list
  - watch
  - create
  - update
  - patch
  - delete
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: vc-manager-rolebinding
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: vc-manager-role
subjects:
- kind: ServiceAccount
  name: vc-manager
  namespace: vc-manager
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: vc-manager
  namespace: vc-manager
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: vc-manager
  namespace: vc-manager
  labels:
    app: vc-manager
spec:
  replicas: 1
  selector:
    matchLabels:
      app: vc-manager
  template:
    metadata:
      creationTimestamp: null
      labels:
        app: vc-manager
        virtualcluster-webhook: "true"
    spec:
      serviceAccountName: vc-manager
      imagePullSecrets:
      - name: myrireg-pull-secret
      containers:
      - command:
        - "/manager"
        args:
        - --disable-stacktrace=true
        - --enable-webhook=true
        #  image: virtualcluster/manager-amd64
        #  image: ghcr.io/myriplane/vc-manager-amd64:manglefix
        image: {{MYRIREGISTRY}}/{{VC_MANAGER}}:{{VC_MANAGER_TAG}}
        imagePullPolicy: Always
        name: vc-manager
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: vc-syncer-role
rules:
- apiGroups:
    - coordination.k8s.io
  resources:
    - leases
  verbs:
    - get
    - list
    - watch
    - create
    - update
    - patch
    - delete
- apiGroups:
    - ""
  resources:
    - configmaps
    - endpoints
    - namespaces
    - pods
    - secrets
    - services
    - serviceaccounts
    - persistentvolumeclaims
  verbs:
    - get
    - list
    - watch
    - create
    - update
    - patch
    - delete
    - deletecollection
- apiGroups:
    - extensions
  resources:
    - ingresses
  verbs:
    - get
    - list
    - watch
    - create
    - update
    - patch
    - delete
    - deletecollection
- apiGroups:
    - scheduling.k8s.io
  resources:
    - priorityclasses
  verbs:
    - get
    - list
    - watch
    - create
    - update
    - patch
    - delete
- apiGroups:
    - ""
    - storage.k8s.io
  resources:
    - events
    - nodes
    - persistentvolumes
    - storageclasses
  verbs:
    - get
    - list
    - watch
- apiGroups:
    - ""
    - storage.k8s.io
  resources:
    - events
  verbs:
    - create
    - patch
- apiGroups:
    - ""
  resources:
    - namespaces/status
    - pods/status
    - services/status
    - nodes/status
    - persistentvolumes/status
    - persistentvolumeclaims/status
  verbs:
    - get
- apiGroups:
    - tenancy.x-k8s.io
  resources:
    - virtualclusters
  verbs:
    - get
    - list
    - watch
- apiGroups:
    - tenancy.x-k8s.io
  resources:
    - virtualclusters/status
  verbs:
    - get
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: vc-syncer-rolebinding
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: vc-syncer-role
subjects:
  - kind: ServiceAccount
    name: vc-syncer
    namespace: vc-manager
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: vc-syncer
  namespace: vc-manager
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: vc-syncer
  namespace: vc-manager
  labels:
    app: vc-syncer
spec:
  replicas: 1
  selector:
    matchLabels:
      app: vc-syncer
  template:
    metadata:
      creationTimestamp: null
      labels:
        app: vc-syncer
    spec:
      serviceAccountName: vc-syncer
      imagePullSecrets:
      - name: myrireg-pull-secret
      containers:
        - command:
            - /syncer
          image: {{MYRIREGISTRY}}/{{VC_SYNCER}}:{{VC_SYNCER_TAG}}
          imagePullPolicy: Always
          name: vc-syncer
          livenessProbe:
            failureThreshold: 3
            initialDelaySeconds: 30
            periodSeconds: 20
            successThreshold: 1
            tcpSocket:
              port: 8080
            timeoutSeconds: 1
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  creationTimestamp: null
  name: vn-agent-role
rules:
- apiGroups:
  - ""
  resources:
  - pods
  - pods/log
  - pods/exec
  - pods/portforward
  - nodes/proxy
  verbs:
  - get
  - list
  - create
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: vn-agent-rolebinding
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: vn-agent-role
subjects:
- kind: ServiceAccount
  name: vn-agent
  namespace: vc-manager
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: vn-agent
  namespace: vc-manager
---
apiVersion: v1
kind: Secret
metadata:
  name: empty-kubelet-client
  namespace: vc-manager
data:
  client.crt: ""
  client.key: ""
---
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: vn-agent
  namespace: vc-manager
  labels:
    app: vn-agent
spec:
  selector:
    matchLabels:
      app: vn-agent
  template:
    metadata:
      creationTimestamp: null
      labels:
        app: vn-agent
    spec:
      serviceAccountName: vn-agent
      hostNetwork: true
      imagePullSecrets:
      - name: myrireg-pull-secret
      containers:
        - command:
          - /vn-agent
          - --metrics-addr=:9111
          - --cert-dir=/home/nonroot/
          - --kubelet-client-certificate=/etc/vn-agent/pki/client.crt
          - --kubelet-client-key=/etc/vn-agent/pki/client.key
          # image: virtualcluster/vn-agent-amd64
          image: {{MYRIREGISTRY}}/{{VN_AGENT}}:{{VN_AGENT_TAG}}
          imagePullPolicy: Always
          name: vn-agent
          volumeMounts:
          - name: kubelet-client-cert
            mountPath: /etc/vn-agent/pki/
      volumes:
      - name: kubelet-client-cert
        secret:
          secretName: empty-kubelet-client
`

const MULTITENANCY_COMPONENTS_DEBUG = `
apiVersion: v1
kind: Namespace
metadata:
  name: vc-manager
---
apiVersion: v1
kind: Secret
metadata:
  name: myrireg-pull-secret
  namespace: vc-manager
type: kubernetes.io/dockerconfigjson
data:
  .dockerconfigjson: {{MYRIREGISTRY_CREDENTIALS}}
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  creationTimestamp: null
  name: vc-manager-role
rules:
- apiGroups:
  - certificates.k8s.io
  resources:
  - signers
  resourceNames:
  # Support legacy versions, before signerName was added
  - kubernetes.io/legacy-unknown
  verbs:
  - approve
- apiGroups:
  - certificates.k8s.io
  resources:
  - certificatesigningrequests
  - certificatesigningrequests/approval
  verbs:
  - get
  - list
  - watch
  - create
  - update
  - patch
  - delete
- apiGroups:
  - tenancy.x-k8s.io
  resources:
  - clusterversions
  verbs:
  - get
  - list
  - watch
  - create
  - update
  - patch
  - delete
- apiGroups:
  - tenancy.x-k8s.io
  resources:
  - clusterversions/status
  verbs:
  - get
  - update
  - patch
- apiGroups:
  - apps
  resources:
  - statefulsets
  verbs:
  - get
  - list
  - watch
  - create
  - update
  - patch
  - delete
- apiGroups:
  - apps
  resources:
  - statefulsets/status
  verbs:
  - get
  - update
  - patch
- apiGroups:
  - ""
  resources:
  - services
  - events
  verbs:
  - get
  - list
  - watch
  - create
  - update
  - patch
  - delete
- apiGroups:
  - ""
  resources:
  - services/status
  verbs:
  - get
  - update
  - patch
- apiGroups:
  - ""
  resources:
  - secrets
  verbs:
  - get
  - list
  - watch
  - create
  - update
  - patch
  - delete
- apiGroups:
  - ""
  resources:
  - secrets/status
  verbs:
  - get
  - update
  - patch
- apiGroups:
  - ""
  resources:
  - configmaps
  verbs:
  - get
  - list
  - watch
  - create
  - update
  - patch
  - delete
- apiGroups:
  - ""
  resources:
  - configmaps/status
  verbs:
  - get
  - update
  - patch
- apiGroups:
  - ""
  resources:
  - namespaces
  verbs:
  - get
  - list
  - watch
  - create
  - update
  - patch
  - delete
- apiGroups:
  - tenancy.x-k8s.io
  resources:
  - virtualclusters
  verbs:
  - get
  - list
  - watch
  - create
  - update
  - patch
  - delete
- apiGroups:
  - tenancy.x-k8s.io
  resources:
  - virtualclusters/status
  verbs:
  - get
  - update
  - patch
- apiGroups:
  - tenancy.x-k8s.io
  resources:
  - clusterversions
  verbs:
  - get
  - list
  - watch
- apiGroups:
  - tenancy.x-k8s.io
  resources:
  - clusterversions/status
  verbs:
  - get
- apiGroups:
  - admissionregistration.k8s.io
  resources:
  - mutatingwebhookconfigurations
  - validatingwebhookconfigurations
  verbs:
  - get
  - list
  - watch
  - create
  - update
  - patch
  - delete
- apiGroups:
  - coordination.k8s.io
  resources:
  - leases
  verbs:
  - get
  - list
  - watch
  - create
  - update
  - patch
  - delete
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: vc-manager-rolebinding
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: vc-manager-role
subjects:
- kind: ServiceAccount
  name: vc-manager
  namespace: vc-manager
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: vc-manager
  namespace: vc-manager
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: vc-manager
  namespace: vc-manager
  labels:
    app: vc-manager
spec:
  replicas: 1
  selector:
    matchLabels:
      app: vc-manager
  template:
    metadata:
      creationTimestamp: null
      labels:
        app: vc-manager
        virtualcluster-webhook: "true"
    spec:
      serviceAccountName: vc-manager
      imagePullSecrets:
      - name: myrireg-pull-secret
      containers:
      - command:
        - "/manager"
        args:
        - --disable-stacktrace=true
        - --enable-webhook=true
#        image: virtualcluster/manager-amd64
#        image: ghcr.io/myriplane/vc-manager-amd64:manglefix
        image: {{MYRIREGISTRY}}/{{VC_MANAGER}}:{{VC_MANAGER_TAG}}
        imagePullPolicy: Always
        name: vc-manager
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: vc-syncer-role
rules:
- apiGroups:
    - coordination.k8s.io
  resources:
    - leases
  verbs:
    - get
    - list
    - watch
    - create
    - update
    - patch
    - delete
- apiGroups:
    - ""
  resources:
    - configmaps
    - endpoints
    - namespaces
    - pods
    - secrets
    - services
    - serviceaccounts
    - persistentvolumeclaims
  verbs:
    - get
    - list
    - watch
    - create
    - update
    - patch
    - delete
    - deletecollection
- apiGroups:
    - extensions
  resources:
    - ingresses
  verbs:
    - get
    - list
    - watch
    - create
    - update
    - patch
    - delete
    - deletecollection
- apiGroups:
    - scheduling.k8s.io
  resources:
    - priorityclasses
  verbs:
    - get
    - list
    - watch
    - create
    - update
    - patch
    - delete
- apiGroups:
    - ""
    - storage.k8s.io
  resources:
    - events
    - nodes
    - persistentvolumes
    - storageclasses
  verbs:
    - get
    - list
    - watch
- apiGroups:
    - ""
    - storage.k8s.io
  resources:
    - events
  verbs:
    - create
    - patch
- apiGroups:
    - ""
  resources:
    - namespaces/status
    - pods/status
    - services/status
    - nodes/status
    - persistentvolumes/status
    - persistentvolumeclaims/status
  verbs:
    - get
- apiGroups:
    - tenancy.x-k8s.io
  resources:
    - virtualclusters
  verbs:
    - get
    - list
    - watch
- apiGroups:
    - tenancy.x-k8s.io
  resources:
    - virtualclusters/status
  verbs:
    - get
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: vc-syncer-rolebinding
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: vc-syncer-role
subjects:
  - kind: ServiceAccount
    name: vc-syncer
    namespace: vc-manager
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: vc-syncer
  namespace: vc-manager
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: vc-syncer
  namespace: vc-manager
  labels:
    app: vc-syncer
spec:
  replicas: 1
  selector:
    matchLabels:
      app: vc-syncer
  template:
    metadata:
      creationTimestamp: null
      labels:
        app: vc-syncer
    spec:
      serviceAccountName: vc-syncer
      imagePullSecrets:
      - name: myrireg-pull-secret
      containers:
        - command:
            - /syncer
          #image: virtualcluster/syncer-amd64
          # image: ghcr.io/myriplane/vc-syncer-amd64:manglefix
          image: {{MYRIREGISTRY}}/{{VC_SYNCER}}:{{VC_SYNCER_TAG}}
          imagePullPolicy: Always
          name: vc-syncer
          livenessProbe:
            failureThreshold: 3
            initialDelaySeconds: 30
            periodSeconds: 20
            successThreshold: 1
            tcpSocket:
              port: 8080
            timeoutSeconds: 1
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  creationTimestamp: null
  name: vn-agent-role
rules:
- apiGroups:
  - ""
  resources:
  - pods
  - pods/log
  - pods/exec
  - pods/portforward
  - nodes/proxy
  verbs:
  - get
  - list
  - create
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: vn-agent-rolebinding
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: vn-agent-role
subjects:
- kind: ServiceAccount
  name: vn-agent
  namespace: vc-manager
---
apiVersion: v1
kind: ServiceAccount
metadata:
  name: vn-agent
  namespace: vc-manager
---
apiVersion: v1
kind: Secret
metadata:
  name: empty-kubelet-client
  namespace: vc-manager
data:
  client.crt: ""
  client.key: ""
---
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: vn-agent
  namespace: vc-manager
  labels:
    app: vn-agent
spec:
  selector:
    matchLabels:
      app: vn-agent
  template:
    metadata:
      creationTimestamp: null
      labels:
        app: vn-agent
    spec:
      serviceAccountName: vn-agent
      hostNetwork: true
      imagePullSecrets:
      - name: myrireg-pull-secret
      containers:
        - command:
          - /vn-agent
          - --metrics-addr=:9111
          - --cert-dir=/etc/vn-agent/
          - --kubelet-client-certificate=/etc/vn-agent/pki/client.crt
          - --kubelet-client-key=/etc/vn-agent/pki/client.key
          # image: ghcr.io/myriplane/vn-agent-amd64:manglefix
          image: {{MYRIREGISTRY}}/{{VN_AGENT}}:{{VN_AGENT_TAG}}
          # image: virtualcluster/vn-agent-amd64
          imagePullPolicy: Always
          name: vn-agent
          volumeMounts:
          - name: kubelet-client-cert
            mountPath: /etc/vn-agent/pki/
      volumes:
      - name: kubelet-client-cert
        secret:
          secretName: empty-kubelet-client
`
