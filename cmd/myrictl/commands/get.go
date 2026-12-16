// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/TylerBrock/colorjson"
	"github.com/myriplane/config"
	"github.com/myriplane/log"
	objspec "github.com/myriplane/pkg/apispec/v1/object"
	"github.com/spf13/cobra"
	"google.golang.org/grpc"
)

const GETHELP = `See 'myrictl get -h' for help and examples`

// typically of the form: md/{ID} hook/{ID} vc/{ID} cluster/{ID} etc. or md/{ID},{ID}...
type ObjIdentifier struct {
	Type string   // md, hook, vc, cluster, etc.
	ID   []string // on or more IDs
}

// get is a rollup command for getting information about
// a bunch of different objects myriple has APIs for
func CmdGet(cmd *cobra.Command, args []string) error {

	SetLogLevel()
	conf := config.GetCtlConfig()
	logcmd := log.GetSubLogger("status")

	if len(args) < 1 {
		ExitWithError("need object type and identity. Example: transcript md/{metadeployment ID} or transcript hook/{hook ID}", nil)
	}

	//	subcommand := args[0]

	// pop off the first arg
	objtype := args[0]
	args = args[1:]
	//	var noconfig bool
	readerr, processerr := config.GetCtlConfigStatus()
	if readerr != nil {
		ExitWithError("Config read error. Is config setup? Use init command.", readerr)
		// logcmd.Errorf("Config read error: %v\n", readerr)
		// fmt.Fprintf(os.Stderr, "Is a config setup? Use init.\n")
		// os.Exit(2)
		//		log.Warnf("Error reading config file: %v", readerr)
	}
	if processerr != nil {
		ExitWithError("Error processing config file", processerr)
	}

	if conf.APIUrl == "" {
		ExitWithError("Need API URL. Have your ran config?", nil)
	}

	if config.GetCtlRuntimeConfig().LoginAdmin {
		fmt.Printf("Logging in as admin\n")
	} else {
		fmt.Printf("Logging in as user\n")
	}

	// let's determine the type of patch

	// var yamldata []byte
	// var err error
	// first arg is the YAML file

	// if len(args) > 0 && len(args[0]) > 0 {
	// 	yamldata, err = os.ReadFile(args[0])
	// 	if err != nil {
	// 		ExitWithError("Error reading file", err)
	// 	}
	// } else {
	// 	// try stdin
	// 	fmt.Printf("Reading from stdin...\n")
	// 	yamldata, err = os.ReadFile("/dev/stdin")
	// 	if err != nil {
	// 		ExitWithError("Usage: apply [file(s)...] | [ stdin ]\nError reading stdin", err)
	// 	}
	// }

	// ok - let's call the correct API

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(config.GetCtlRuntimeConfig().Timeout)*time.Second)
	defer cancel()

	req := &objspec.GetObjectsRequest{
		Objtype: objtype,
		Objids:  make([]string, 0),
	}

	// the args is a list of desired resources
	req.Objids = append(req.Objids, args...)

	reqfactory, err := GetReqFactoryForConfig()
	if err != nil {
		err = fmt.Errorf("could not create request: %v", err)
		return err
	}

	if config.GetCtlRuntimeConfig().GrpcIfPossible {
		log.Debugf("GRPC method")
		grpcaddr := config.CtlBaseURL()
		logcmd.Debugf("Connecting to GRPC @ %s", grpcaddr)
		var grpcconn *grpc.ClientConn
		grpcconn, err = reqfactory.GetGRPCConn(grpcaddr)

		if err != nil {
			logcmd.Errorf("Error creating grpc connection: %v", err)
			os.Exit(2)
		}

		client := objspec.NewObjectServiceClient(grpcconn)

		resp, err := client.GetObjWithOpts(ctx, req)

		if err != nil {
			logcmd.Errorf("Error getting objects: %v", err)
			os.Exit(2)
		}

		if len(resp.Multi) < 1 {
			fmt.Printf("No objects found\n")
		}
		multis := resp.GetMulti()
		for id, tuple := range multis {
			//			log.Debugf("entry: %s %v", id, tuple)
			fmt.Printf("%s:  \n", id)
			if tuple.Error != "" {
				fmt.Printf("      Error: %s\n", tuple.Error)
			} else if !tuple.Empty {
				log.Debugf("Decoding data: %d bytes", len(tuple.Data))
				// attempt to decode the data

				var obj map[string]interface{}
				_ = json.Unmarshal([]byte(tuple.Data), &obj)
				f := colorjson.NewFormatter()
				f.Indent = 2
				s, _ := f.Marshal(obj)
				fmt.Println(string(s))

				// NOTE: FIXME - using objapi.FromProtojsonToObj(objtype, tuple.Data) or if we change to bytes instead of JSON
				// objapi.FromBytesToObj(objtype, tuple.Data) - is hanging proto modules in an infinite loop
				// I can't figure out why, but it's not working. So for now we just dump the objects as JSON - and encdoded in JSON in the API

				// BROKEN:
				// obji, err := objapi.FromProtojsonToObj(objtype, tuple.Data)
				// if err != nil {
				// 	fmt.Printf("      Error decoding data: %s\n", err)
				// } else {

				// 	// Dump to a string
				// 	spew.Config.Indent = "  "
				// 	// spew.Config.DisablePointerAddresses = true
				// 	spew.Config.DisableCapacities = true
				// 	spew.Config.SpewKeys = true
				// 	spew.Config.DisableMethods = true
				// 	//			spew.Config. = false // Color doesn't work in strings

				// 	dumpStr := spew.Sdump(obji)
				// 	fmt.Println(dumpStr) // Print th

				// }

			}

		}

		// switch objtype {
		// case objspec.OBJECT_METADEPLOYMENT:
		// 	fmt.Printf("MetaDeployment(s):\n")

		// }

		// clusterspec.NewClusterServiceClient(grpcconn)
		// err = determine.DoPatch(patchInfo, grpcconn)
	} else {
		log.Debugf("REST method")
		// err = determine.DoPatchREST(patchInfo, reqfactory)
	}

	if err != nil {
		logcmd.Errorf("Error patching: %v", err)
		os.Exit(2)
	}

	return nil
}
