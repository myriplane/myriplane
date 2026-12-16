# Developer Guide

## Setup

### Prerequisites

Tools:

*Note: Ubuntu and other distros tend to have very old `protoc` installs.*

Golang:
- `go` version `1.23`, https://go.dev/doc/manage-install

Install components needed for gRPC...
- Install `protoc` - use the official releases here: https://github.com/protocolbuffers/protobuf/releases/
- Install `protoc-gen-go` and `protoc-gen-go-grpc`. https://grpc.io/docs/languages/go/quickstart/

Make sure `protoc-gen-go`, `protoc-gen-go-grpc` and `protoc` are all in your `PATH`.

And these tools:
- `make`

In Linux this should achieve the required dependencies:

```bash
sudo apt-get update && sudo apt-get install -y protobuf-compiler make
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@latest
go install github.com/grpc-ecosystem/grpc-gateway/v2/protoc-gen-grpc-gateway@latest
go install github.com/grpc-ecosystem/grpc-gateway/v2/protoc-gen-openapiv2@latest
go install github.com/srikrsna/protoc-gen-gotag@latest
```

(and build `protoc-gen-openapi-v3` plugin - as per above)

---

### Certificate

You will need to create a usable SSL certificate for the browser facing server.

Clone the repo: https://github.com/FiloSottile/mkcert on the machine which is going to be using a browser to test myriplane.

Generate / install the mkcert CA. See the [README.md](https://github.com/FiloSottile/mkcert/blob/master/README.md) for `mkcert`.

Create a myriplane login certificate:

```
% ../mkcert/mkcert loginmyriplane loginmyriplane.local

Created a new certificate valid for the following names 📜
 - "loginmyriplane"
 - "loginmyriplane.local"

The certificate is at "./loginmyriplane+1.pem" and the key at "./loginmyriplane+1-key.pem" ✅
...
```

Make sure `loginmyriplane+1.pem` and `loginmyriplane+1-key.pem` are placed in the top of the `myriplane` repo.

You will also need to update your `/etc/hosts` file with the IP address of the machine running your docker container. This might simply be `127.0.0.1` if you are running locally:

```
% cat /etc/hosts
...
127.0.0.1       loginmyriplane loginmyriplane.local dex
127.0.0.1       etcd0
...
```

### Running etcd (local dev)

Assume `docker` and `docker compose` are installed. This uses the `gcr.io` docker image from the etcd dev team (not Bitnami or something else).

In one terminal:

```
./run-etcd-dev-ssl-peer-dex.sh
```

Logs should print. This will setup a 3 peer etcd not too dissimilar to K8s with TLS peering and TLS client support.

Verify it is peering:

```
$ ./run-check-peers-dev.sh
1f6fd35e3327767a, started, etcd1, https://etcd1:2380, https://etcd1:2379, false
4acd0a1e9189cd7a, started, etcd2, https://etcd2:2380, https://etcd2:2379, false
ce2d9673302aa346, started, etcd0, https://etcd0:2380, https://etcd0:2379, false
```

Notice:
```
$ docker network list
NETWORK ID     NAME                      DRIVER    SCOPE
...
b4464512e0fa   etcd-dev-etc_etcd-net     bridge    local
```

This is the network where all three nodes are peering.

Now you need a container running on this same network to talk to all three nodes in true failover fashion.

```
./run-live-dev-container.sh
```

This will start a container called `golang-dev-env-container` that just sleeps forever. It uses the `golang` base image.

It will automatically mount your `myriplane` repo directory in a volume (the directory the script lives in).

Now run:

```
./exec-sh-live-dev.sh
```

You now have a shell into the dev container.

```
root@d590574c15bb:/go/src/app# ping etcd1
PING etcd1 (192.168.176.3) 56(84) bytes of data.
64 bytes from etcd1.etcd-dev-etc_etcd-net (192.168.176.3): icmp_seq=1 ttl=64 time=0.137 ms
64 bytes from etcd1.etcd-dev-etc_etcd-net (192.168.176.3): icmp_seq=2 ttl=64 time=0.170 ms
```

`ping` on `etcd0` `etcd1` and `etcd2` should work.

Now try a simple KV store / retrieve:

```
root@d590574c15bb:/go/src/app/# cd cmd/simpleetcd/
root@d590574c15bb:/go/src/app/cmd/simpleetcd# ./simpleetcd ../../etcd-dev-etc/
```

If you chose to put etcd-dev-etc somewhere else using the env vars supported by the script then adjust.

It is working when you see:
```
root@d590574c15bb:/go/src/app/cmd/simpleetcd# ./simpleetcd ../../etcd-dev-etc/
Successfully set key-value pair: sample_key = sample_value
Retrieved key-value pair: sample_key = sample_value
```

If it is not working, first check your docker setup and DNS. Make sure DNS works - if DNS does not work nothing will.

### Running Tests

For tests to run locally talking to the etcd instance, or to dex, make sure your local `/etc/hosts` file is setup correctly:

```
127.0.0.1 loginmyriplane loginmyriplane.local dex
127.0.0.1 etcd0
...
```

---

## About HTTP, gRPC, and gRPC-REST

Myriplane runs everything behind a TLS HTTPS server, but runs both gRPC and REST APIs. This is done through a custom handler, and is in HTTPServer. Look at pkg/server/http/server.go for details.

### API specifications

APIs should be specified in gRPC proto files first. See pkg/apispec/v1 for examples. This is true for internal APIs (between myriplane and myriagent) and external APIs such as those used by myrictl or published APIs. 

If a user prefers to make a REST call vs a binary gRPC this is fine, b/c API code is automativally generated for both. 

If a package of APIs under apispec does not need to be external, we simply won't regiter that API with the non-GRPC HTTP handler. 


### Debugging tools

- curl
- [grpcurl](https://github.com/fullstorydev/grpcurl)
- Use the [grpc go debug env vars](https://pkg.go.dev/google.golang.org/grpc/examples/features/debugging#section-readme)

Example:

```
GRPC_GO_LOG_VERBOSITY_LEVEL=99 GRPC_GO_LOG_SEVERITY_LEVEL=info ./myriplane --log-level debug -d -c example-config.yaml run
```


