// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package grpcserver

// import (
// 	"context"
// 	"fmt"
// 	"net"
// 	"os"
// 	"sync"

// 	"github.com/soheilhy/cmux"
// //	"github.com/myriplane/cmd/cmuxtest/examplepb"

// 	"google.golang.org/grpc"
// )

// type Server struct {
// 	examplepb.UnimplementedExampleServiceServer
// }

// func (s *Server) SayHello(ctx context.Context, req *examplepb.HelloRequest) (*examplepb.HelloResponse, error) {
// 	return &examplepb.HelloResponse{Message: "Hello " + req.Name}, nil
// }

// func (s *Server) StreamHello(req *examplepb.HelloRequest, stream examplepb.ExampleService_StreamHelloServer) error {
// 	for i := 0; i < 10; i++ {
// 		stream.Send(&examplepb.HelloResponse{Message: fmt.Sprintf("Hello %s %d", req.Name, i)})
// 	}
// 	return nil
// }

// func StartServer(grpcServer *grpc.Server, l net.Listener, wg *sync.WaitGroup, stopChan chan struct{}) {
// 	defer wg.Done()

// 	go func() {
// 		<-stopChan
// 		grpcServer.GracefulStop()
// 	}()

// 	if err := grpcServer.Serve(l); err != cmux.ErrListenerClosed {
// 		fmt.Fprintf(os.Stderr, "grpcServer.Serve error: %v\n", err)
// 	}

// }
