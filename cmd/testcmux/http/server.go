// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package httpserver

import (
	"net/http"
	"sync"

	"google.golang.org/grpc"
)

func StartServer(certFile, keyFile, caFile, grpcPort string, grpcServer *grpc.Server, httpMux *http.ServeMux, wg *sync.WaitGroup, stopChan chan struct{}) {
	// defer wg.Done()

	// certificate, err := tls.LoadX509KeyPair(certFile, keyFile)
	// if err != nil {
	// 	panic(err)
	// }

	// certPool := x509.NewCertPool()
	// ca, err := ioutil.ReadFile(caFile)
	// if err != nil {
	// 	panic(err)
	// }
	// if ok := certPool.AppendCertsFromPEM(ca); !ok {
	// 	panic("Failed to append CA certs")
	// }

	// creds := credentials.NewTLS(&tls.Config{
	// 	Certificates: []tls.Certificate{certificate},
	// 	ClientAuth:   tls.RequireAndVerifyClientCert,
	// 	ClientCAs:    certPool,
	// })

	// mux := runtime.NewServeMux()
	// opts := []grpc.DialOption{grpc.WithTransportCredentials(creds)}
	// ctx := context.Background()
	// err = examplepb.RegisterExampleServiceHandlerFromEndpoint(ctx, mux, "localhost"+grpcPort, opts)
	// if err != nil {
	// 	panic(err)
	// }

	// httpMux.Handle("/v1/", mux)

	// go func() {
	// 	<-stopChan
	// }()
}
