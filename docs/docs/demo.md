## Myriplane Tutorial

#### Prerequisites
- Linux dev environment only
- Go 1.22+
- Docker
- Docker Compose
- All dev tools mentioned in the [README.md](README.md#setup-dev-env)
- Follow the instructions in [README.md](README.md#prereqs) to install the protobuf tools
- Follow the instructions in [README.md](README.md#certificate) to create a local SSL certificate using `mkcert`

For instance:
```
/workdir
   /myriplane
   /cluster-api-provider-nested
```

## Demo overview

General steps:
- Create cluster with `wrangler`
- Create all virtual clusters with `wrangler`
- Setup myriplane (build, create admin password, etc)
- Import cluster with `myrictl`
- Create tenant with `myrictl`
- Assign tenant to virtual cluster(s) with `myrictl apply`
- Apply a `MetaDeployment` to the tenant with `myrictl apply`

### Build

To build locally, run:

```
make local setcap
```

This will build the binary and set the necessary capabilities for the binary to run and listen on low numbered ports such as 443.

To build for all architectures, run:

```
make
```

### Create an initial config

In the `myriplane` repo root run:

Run:

```
./myriplane -d -v 2 init -c my-config.yaml
Generate a password hash for the config file.
Enter secret:
Enter secret again:
Hash verified.
Config generated. Wrote to my-config.yaml
```

This will create a config file in `my-config.yaml` with a root password hash you specify. The root password is stored as argon2 hash in the config file. This is used to authenticate the root user. All other users will authenticate using the `dex` backend.

> A note on myriplane switches:
>
> The `-d` flag will run the binary in debug mode.<br>The `-v 2` flag will run the binary in verbose mode, with a `2` level of verbosity.<br>
> Use `-h` to see all available flags.

The config file is not complete yet. Now we need generate certificates for communication between the `myriplane` server `etcd` and `dex`.

### Generate certificates

Myriplane uses `etcd` as a backend for storing user data. It uses `dex` as an OpenID Connect provider. We need to generate certificates to communicate with `etcd` and `dex` securely.

Here is generally how the components communicate:
```
  +------------+           +-------------------+
  |            |   gRPC    |                   |
  |  myrictl   |-----------|     mryiplane     |
  |            |  or REST  |                   |
  +------------+    TLS    +--------+----------+
                                    |
                     +--------------+-------+
               mTLS  |                      |
                     v                      |
               +-----+-----+                |
               |           |                |
               |    dex    |                | mTLS
               |           |                |
               +-----+-----+                |
                     |  TLS                 |
                     |                      |
                     +-----+----------+-----+----+
                           |          |          |
                           v          v          v
                       +--------+ +--------+ +--------+
                       |  etcd0 | |  etcd1 | |  etcd2 |
                       +--------+ +--------+ +--------+
```
Myriplane, dex and etcd can all be scaled horizontally.

`myrictl` is a CLI tool that can be used to interact with the `myriplane` server.

The easiest way to generate certificates is to use the script provided in the `myriplane` repo root:

Start this in a separate terminal:
```bash
./run-etcd-dev-ssl-peer-dex.sh
... [key and cert generation output]
[+] Running 6/6
 ✔ Network etcd-dev-etc_etcd-net  Created  0.1s
 ✔ Network etcd-dev-etc_default   Created  0.1s
 ✔ Container etcd2                Created  0.1s
 ✔ Container etcd1                Created  0.1s
 ✔ Container etcd0                Created  0.1s
 ✔ Container dex                  Created  0.1s
...
log output
...
```
This script will generate certificates for `etcd`, `dex` and `myriplane` server and the approrpriate configuration files and start them in containers.

You now have the following containers running:
```
$ docker ps
CONTAINER ID   IMAGE
05fb3001c1f4   gcr.io/etcd-development/etcd:v3.5.2   ...
467093a2d9ef   gcr.io/etcd-development/etcd:v3.5.2   ...
66687bc880ce   ghcr.io/dexidp/dex:latest             ...
0a04b839a04e   gcr.io/etcd-development/etcd:v3.5.2   ...
```
and something similar to:
```
$ docker network ls
NETWORK ID     NAME                    DRIVER    SCOPE
19500fd8bd57   bridge                  bridge    local
0dd2a9e37b39   etcd-dev-etc_default    bridge    local
9433508f569f   etcd-dev-etc_etcd-net   bridge    local
384974a91744   host                    host      local
f8749641cb5d   none                    null      local
```
The components myriplane needs are now all running. We just need to adjust the config slightly.

> Note: The `etcd-dev-etc_etcd-net` network is used by `etcd` to communicate with each other. The `etcd-dev-etc_default` network is used by `dex` to communicate with `etcd`. <br><br>The script exposes one of the etcd instances (`etcd0`) onto the `host` network so myriplane can talk to it during development without having to start in a container.<br><br>The script also exposes `dex` on the `host` network so we can access it from the machine browser.

### Configure myriplane to use `etcd` and `dex` certs

Assuming you have followed the instructions above and also ran `mkcert` as per the README.md - you simply need to modify your example myconfig.yaml file to use the generated certs - it should look something like this:

```yaml
redirect_uri: http://loginmyriplane:5555/callback
#client_id:
#client_secret:
issuer_url: http://dex:5556
#listen: :8080
tls_cert: "{{this}}/myri-dev-etc/loginmyriplane+1.pem"
tls_key: "{{this}}/myri-dev-etc/loginmyriplane+1-key.pem"
issuer_root_ca:
log_level: debug
client_id: myriplane-dex
client_secret: ZXhhbXBsZS1hcHAtc2VjcmV0
etcd:
    endpoints:
        - https://etcd0:2379
        - https://etcd1:2379
        - https://etcd2:2379
    tls_cert: "{{this}}/etcd-dev-etc/client.crt"
    tls_key: "{{this}}/etcd-dev-etc/client.key"
    tls_ca: "{{this}}/etcd-dev-etc/ca.crt"
    namespace: myriplane
root_user_hash: $argon2id$v=19$m=16384,t=12,p=4$ntH5RV0GaEfSTlgxbGrAQw$VLi/vue/xBqCWxJm2YwTX5IrNJDe7moI9PQ3tHz9FoBosVgcY28fm+kUZYM7GzzM
tune:
    cluster_controller_reconcile_timer: 15s
```

You can move files around as you wish. The `{{this}}` is a special variable that will be replaced with the path to the directory where the config file is located.

##Init myrictl to create myrictl.yaml file

```
./myrictl  init
```
## Start myriplane

```
./myriplane -v 2 -d -c my-config.yaml run
```

Myriplane will start in the foreground and dump logs to the terminal.

## Login with myrictl

To login with myrictl, run:

```
./myrictl login admin
```

This will prompt you for the root password, which is what you set in the config file for myriplane earlier.

If you don't already have one, myrictl will create a `~/.myri/myrictl.yaml` file for you. This file contain among other things the JWT token that myriplane uses to authenticate users. You should protect it appropriately.

## Verify connectivity

To verify connectivity, run:

```
$ ./myrictl --admin -g status
Logging in as admin
Status: OK
```

An `OK` means your token is valid and you can access myriplane as an admin user with `myrictl`.

Note the `-g` is currently required to get the status of the cluster. This is b/c we have only implemented the grpc version of the API in most places for now.

## Import a cluster

_Example:_ Here `testapply` will be the name of the cluster im myriplane. `~/.kube/testapply-kmaster` is the path to the kubeconfig file for this cluster.

```
./myrictl -g --admin import-cluster --cluster-name <cluster-name> <kubeconfig-path>
Ex- ./myrictl -g --admin import-cluster --cluster-name testapply ~/.kube/testapply-kmaster
```

Clusters are imported by specifying the kubeconfig file to import. You must run this action as a admin.

During the import process, myriplane will check the cluster for connectivity, and the store all authentication data in the etcd backend. It will also check for virtual clusters, get their authentication data and store it in the etcd backend.

In this example we show importing a cluster called `testapply`. This cluster has a virtual cluster called `vc-sample-1`.

Once imported, clusters are periodically checked for connectivity and any virtual clusters that are found later will be imported as well.

## List clusters

```
./myrictl -g --admin list-clusters
```

This will list all the clusters that have been imported into myriplane.

Example output:

```
  Name: testapply
  Created: 2024-09-16T02:48:33-05:00
  Updated: 2024-09-20T20:51:21-05:00
  Servers:
    https://10.64.179.33:6443
  Stats:
    Status now: OK
    Latency from control plane: 205.59 milliseconds
    Last contact: 2024-09-20T20:51:18-05:00 (12.72 seconds ago)
    Last failure: 2024-09-20T01:29:31-05:00 (19.37 hours ago)
    Contact failure count total: 32
    Contact failure count last hour: 0
    Contact failure count last day: 0
    Contact failure count last week: 0
    Contact failure count last month: 0
    Contact failure events:
      [!]  19.37 hours ago - Get "https://10.64.179.33:6443/api/v1/namespaces/default/pods": context deadline exceeded
      [!]  19.37 hours ago - Get "https://10.64.179.33:6443/api/v1/namespaces/default/pods": net/http: request canceled (Client.Timeout exceeded while awaiting headers)
...
    Event history:
    All time contacts: 1113
  Virtual clusters:
    vc-sample-1
      Last seen: 10.31 seconds ago
      Status: ok
      In cluster namespace: default-f24db8-vc-sample-1
```
<br>

> Note: some stats are currently unimplemented.


## Delete a cluster
If you need to delete a cluster from myriplane, you can do so with the following command.
```
./myrictl -g --admin delete-cluster testapply
```

This will delete the cluster from myriplane.

## Create a tenant

```
./myrictl -g --admin create-tenant <tenant-name>

Ex- ./myrictl -g --admin create-tenant testtenant
```

This will create a tenant in myriplane. A tenant is a group of users that share a common set of permissions.

> Note: A tenant is not a virtual cluster.

A tenant is created with a root user.

## List tenants

```
./myrictl -g --admin list-tenants

Logging in as admin
Tenant: c17d6825-4341-4b96-ab84-6775478e0102
  Name: testtenant
  Description:
  Virtual clusters:
```

This will list all the tenants that have been created in myriplane. This is a new tenant and no virtual clusters have been assigned to it yet.

## Assign a virtual cluster to a tenant

Using our example names above, make a YAML file with the following content:

```yaml
myriApiversion: tenants/v1
kind: Tenant
metadata:
  name: testtenant
spec:
  virtualClusters:
  - name: vc-sample-1
    cluster: testapply
```

Then apply this config:

```
$ ./myrictl -g --admin apply examples/createtenant.yaml
Logging in as admin
07:50:58 INF Details: status:"ok"
```

A status "ok" should be returned. If this fails make sure your tenant name and virtual cluster and cluster names are correct.

## Verify the virtual cluster is assigned to the tenant

```
$ ./myrictl  -g --admin list-tenants
Logging in as admin
Tenant: c17d6825-4341-4b96-ab84-6775478e0102
  Name: testtenant
  Description:
  Virtual clusters:
    [vc-sample-1]
      Cluster: testapply (b859ef88-6c72-40a9-b72e-7a8e7abd754f)
      In cluster namespace: default-f24db8-vc-sample-1
```

Using our example names above, this should show the virtual cluster `vc-sample-1` assigned to the tenant `testtenant`.

## Deploy a MetaDeployment to the tenant

A `MetaDeployment` is a myriplane construct that allows you to deploy a set of Kubernetes objects as a tenant. Let's show a very basic example of deploying a 'hello world' deployment for a tenant.

First we need to create a `MetaDeployment` config file. This is a YAML file with the following content (refer to the `/examples` folder for this file):

```yaml
myriApiversion: meta/v1
kind: MetaDeployment
metadata:
  tenantName: testtenant
  name: my-meta-deployment
spec:
  # deploy on all clusters this tenant can access
  name: my-meta-deployment
  clusterSpec:
    deployOn: all
  # # use one virtual cluster per cluster
  vcSpec:
    perCluster: "1"
    virtual_clusters:
      - name: vc-testtenant1
  deploy:
   - name: meta-deploy-1-all-clusters
     k8s:
      apiVersion: apps/v1
      kind: Deployment
      metadata:
        name: hello-world-deployment
      spec:
        replicas: 1
        selector:
          matchLabels:
            app: hello-world
        template:
          metadata:
            labels:
              app: hello-world
          spec:
            containers:
            - name: hello-world
              image: busybox
              command: ['sh', '-c', 'while true; do echo "Hello, World!"; sleep 5; done']
```

Now you can apply this `MetaDeployment` with this command:

```
$ ./myrictl -g --admin  apply examples/tenantdeploy.yaml
Logging in as admin
08:06:33 INF Details: status:"ok"  uuid:"c17d6825-4341-4b96-ab84-6775478e0102.mymetadeployment"
```

Note: Only the most basic `MetaDeployment` is supported at this time.


## Delete a tenant

```
./myrictl -g --admin delete-tenant testtenant
```

This will delete the tenant from myriplane.

## Export kubeconfigs for a tenant

```
$ ./myrictl --admin -g -o testout export-tenant-kubeconfig  name:testtenant2
```

yields output:

```
Logging in as admin
Wrote kubeconfig to testout/tenant-testtenant2-vc-testtenant2-3.yaml
Wrote kubeconfig to testout/tenant-testtenant2-vc-testtenant2-1.yaml
Wrote kubeconfig to testout/tenant-testtenant2-vc-testtenant2-2.yaml
```

The `-o DIR` flag specifies the output directory. The kubeconfigs will be written to `DIR/tenant-TENANT-VCNAME.yaml`
where `TENANT` is the tenant name, `VCNAME` is the virtual cluster name.

If `-o` is not prsent, all kubeconfigs will be written to stdout.

Multiple tenants can be exported at once, using comma separation in a single arg, as in:

```
$ ./myrictl --admin -g -o testout export-tenant-kubeconfig  name:testtenant2,name:testtenant2,uuid:SOME-UUID-HERE
```

## Subshell for a tenant

You can easily get a KUBECONFIG set for a specific tenant by doing:

```
$ ./myrictl --admin -d -g tenant-shell name:testtenant2.vc-testtenant2-2
```

Where `testtenant2` is the tenant name and `vc-testtenant2-2` is the virtual cluster name belonging to the tenant.

This will start a subshell with the KUBECONFIG set for the tenant `testtenant2` and virtual cluster `vc-testtenant2-2`.

Type `exit` to exit the subshell.

### Optional and useful flags:

These flags are useful for debugging in both the `myriplane` and `myrictl`:
- `-v` verbose mode
- `--verbose2` even more verbose mode
- `-d` debug mode

### More debugging tips

If you want lots of logs from the GRPC libraries set these environment variables:

```
GRPC_TRACE=all GRPC_VERBOSITY=DEBUG GRPC_GO_LOG_VERBOSITY_LEVEL=99 \
  GRPC_GO_LOG_SEVERITY_LEVEL=info ./myriplane -v --verbose2 -d -c my-config.yaml run
```

Will also work with the `myrictl` tool.

---

### Debugging with delve

You can use [delve](https://github.com/go-delve/delve) to debug the `myriplane` server.

Install delve and then run it with the `dlv` command.

```
go install github.com/go-delve/delve/cmd/dlv@latest
```

Example using delve:

```
 dlv exec ./myriplane -- -v --verbose2 -d -c example-config.yaml run
 ```

then command `c`  to continue execution.

Note, `dlv` itself will need to have the correct capabilities set on its binary if `myriplane` is running on a low port like 443. Running as `root` not recommended. Fix it with:

```
sudo setcap 'cap_net_bind_service+ep' $(which dlv)
```

#### Catching fatal panics

Sometimes if myriplane crashes on panic when using delve the stack may unwind. If you want to catch this you can put a breakpoint on the `fatalpanic()` call (an underlying runtime call trigger by `log.Fatal()` and others) with this command in `dlv`.

```
break runtime.fatalpanic
```

Then a `bt` will usually show you the stack unwind where the panic happened.

### Common Issues

An error like this:
```
23:25:27 FTL HTTPServer: Failed to listen and serve (w/ TLS): listen tcp :443: bind: permission denied
```
Did you run `make setcap`? The binary needs to be able to listen on port 443 by default (and 443 is a privileged port). If you don't have the capability bits set correct on the binary, you will get this error.

---
<br>

`myrictl` error:

```
ERR main: Error with c.Execute(): rpc error: code = Unknown desc = invalid token: <nil>
```

Your token is probably expired. You can get a new token by running `myrictl login admin` again.

---
