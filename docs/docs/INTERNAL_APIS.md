# Internal APIs with mTLS Authentication

This document describes how to implement and use internal gRPC APIs that require mTLS (mutual TLS) authentication in myriplane, while serving them on the same port as external APIs.

## Overview

The internal API system allows you to:
- Serve internal APIs that require client certificate authentication
- Use the same port for both internal (mTLS) and external (standard auth) APIs
- Validate client certificates against an internal Certificate Authority
- Maintain backward compatibility with existing public APIs

## Architecture

The implementation uses **service-level authentication** where:
1. The HTTP server requests (but doesn't require) client certificates from all connections
2. gRPC interceptors validate client certificates only for services marked as "internal"
3. Public services continue to use existing authentication mechanisms (JWT, etc.)
4. The same port serves both internal and external APIs

## Configuration

### 1. Configuration File (config.yaml)

Add the internal CA certificate path to your gRPC configuration:

```yaml
grpc:
  listen: ":443"
  tls_cert: "/path/to/server.pem"
  tls_key: "/path/to/server.key"
  tls_ca: "/path/to/ca.pem"
  internal_ca: "/path/to/internal-ca.pem"  # New field for internal APIs
```

### 2. Environment Variables

You can also configure via environment variables:

```bash
export MYRIPLANE_GRPC_INTERNAL_CA="/path/to/internal-ca.pem"
```

### 3. Command Line Flags

```bash
myriplane run --grpc-internal-ca="/path/to/internal-ca.pem"
```

## Certificate Setup

### 1. Create Internal CA

```bash
# Generate internal CA private key
openssl genrsa -out internal-ca.key 4096

# Generate internal CA certificate
openssl req -new -x509 -key internal-ca.key -out internal-ca.pem -days 3650 \
  -subj "/CN=MyriPlane Internal CA"
```

### 2. Create Client Certificates

```bash
# Generate client private key
openssl genrsa -out client.key 2048

# Generate client certificate signing request
openssl req -new -key client.key -out client.csr \
  -subj "/CN=internal-client"

# Sign client certificate with internal CA
openssl x509 -req -in client.csr -CA internal-ca.pem -CAkey internal-ca.key \
  -CAcreateserial -out client.pem -days 365
```

### 3. Server Certificates

The server continues to use its existing TLS certificate for HTTPS/gRPC connections.

## Implementation

### 1. Service Registration

When creating your gRPC server, register services using the appropriate method:

```go
// For internal services (require mTLS)
grpcsrv.RegisterInternalService(&InternalServiceDesc, InternalServiceImpl{})

// For public services (use standard authentication)
grpcsrv.RegisterPublicService(&PublicServiceDesc, PublicServiceImpl{})
```

### 2. Example Internal Service

```go
package myinternalapi

import (
    "context"
    "google.golang.org/grpc"
)

type InternalServiceImpl struct{}

func (s *InternalServiceImpl) InternalMethod(ctx context.Context, req *InternalRequest) (*InternalResponse, error) {
    // This method will only be accessible with valid client certificates
    return &InternalResponse{Message: "Internal data"}, nil
}

// Register the service
var InternalServiceDesc = grpc.ServiceDesc{
    ServiceName: "myinternalapi.InternalService",
    HandlerType: (*InternalServiceServer)(nil),
    Methods: []grpc.MethodDesc{
        {
            MethodName: "InternalMethod",
            Handler:    _InternalService_InternalMethod_Handler,
        },
    },
    Streams:  []grpc.StreamDesc{},
    Metadata: "internal.proto",
}
```

### 3. Server Setup Example

```go
package main

import (
    myrigrpcsrv "github.com/myriplane/pkg/server/grpc"
    myrihttpsrv "github.com/myriplane/pkg/server/http"
)

func main() {
    // Configure HTTP server with internal CA
    httpopts := []myrihttpsrv.HttpServerOpts{
        myrihttpsrv.OptionCertKeyFiles("server.pem", "server.key"),
        myrihttpsrv.OptionListenAddr(":443"),
        myrihttpsrv.OptionInternalCAFile("internal-ca.pem"),
    }
    httpsrv, _ := myrihttpsrv.NewServer(httpopts...)

    // Configure gRPC server with internal CA
    grpcopts := []myrigrpcsrv.GrpcServerOpts{
        myrigrpcsrv.OptionCertKeyFiles("server.pem", "server.key"),
        myrigrpcsrv.OptionInternalCAFile("internal-ca.pem"),
    }
    grpcsrv, _ := myrigrpcsrv.CreateServer(grpcopts...)

    // Register services
    grpcsrv.RegisterInternalService(&InternalServiceDesc, InternalServiceImpl{})
    grpcsrv.RegisterPublicService(&PublicServiceDesc, PublicServiceImpl{})

    // Start servers
    httpsrv.AttachGrpcServer(grpcsrv.Server)
    httpsrv.Start()
    httpsrv.WaitForShutdown()
}
```

## Client Usage

### 1. Internal API Client (with mTLS)

```go
package main

import (
    "crypto/tls"
    "google.golang.org/grpc"
    "google.golang.org/grpc/credentials"
)

func connectInternal() {
    // Load client certificate
    cert, err := tls.LoadX509KeyPair("client.pem", "client.key")
    if err != nil {
        log.Fatal(err)
    }

    // Configure TLS with client certificate
    creds := credentials.NewTLS(&tls.Config{
        Certificates: []tls.Certificate{cert},
        ServerName:   "myriplane-server",
    })

    // Connect to server
    conn, err := grpc.Dial("server:443", grpc.WithTransportCredentials(creds))
    if err != nil {
        log.Fatal(err)
    }
    defer conn.Close()

    // Use internal API
    client := NewInternalServiceClient(conn)
    resp, err := client.InternalMethod(context.Background(), &InternalRequest{})
}
```

### 2. Public API Client (standard authentication)

```go
package main

import (
    "google.golang.org/grpc"
    "google.golang.org/grpc/credentials/insecure"
)

func connectPublic() {
    // Connect without client certificate
    conn, err := grpc.Dial("server:443", grpc.WithTransportCredentials(insecure.NewCredentials()))
    if err != nil {
        log.Fatal(err)
    }
    defer conn.Close()

    // Use public API (requires JWT or other standard auth)
    client := NewPublicServiceClient(conn)
    resp, err := client.PublicMethod(context.Background(), &PublicRequest{})
}
```

## Security Considerations

1. **Certificate Management**: Keep internal CA private keys secure and implement proper certificate rotation
2. **Client Certificate Validation**: Only certificates signed by the internal CA are accepted
3. **Service Isolation**: Internal services are completely isolated from public access
4. **Error Handling**: Authentication failures don't leak sensitive information
5. **Audit Logging**: All internal service access is logged for security monitoring

## Troubleshooting

### Common Issues

1. **"No client certificates presented"**
   - Ensure client is sending certificates
   - Verify certificate and key files are correct

2. **"Client certificate validation failed"**
   - Check if client certificate was signed by the internal CA
   - Verify certificate hasn't expired
   - Ensure internal CA file is correctly configured

3. **"Internal service registration failed"**
   - Verify service descriptor is correct
   - Check for service name conflicts

### Debug Logging

Enable debug logging to see certificate validation details:

```bash
myriplane run --debug --log-level=debug
```

Look for log entries like:
- "Loaded internal CA certificate from..."
- "mTLS validation successful for internal service..."
- "Client certificate validated successfully for subject..."

## Migration Guide

### From Existing Services

To convert an existing public service to internal:

1. Change registration from `RegisterPublicService` to `RegisterInternalService`
2. Update clients to present client certificates
3. Deploy internal CA configuration
4. Test with both internal and external clients

### Backward Compatibility

- Existing public services continue to work unchanged
- No breaking changes to current authentication
- Internal services are additive only

## Performance Impact

- Minimal overhead for certificate validation
- No impact on public services
- TLS handshake slightly increased for certificate exchange
- Service-level validation is fast and efficient

## Next Steps

1. Define your internal service protobuf specifications
2. Implement service handlers
3. Set up certificate infrastructure
4. Register services as internal
5. Update clients to use mTLS authentication
6. Monitor and audit internal API usage 