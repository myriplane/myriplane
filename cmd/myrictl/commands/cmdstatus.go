// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"context"
	"encoding/json"

	//	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/davecgh/go-spew/spew"
	"github.com/myriplane/config"
	"github.com/myriplane/log"
	apiobjects "github.com/myriplane/pkg/apiobjects/v1"
	statussvc "github.com/myriplane/pkg/apispec/v1/status"
	"github.com/myriplane/pkg/queue/apireq"
	"github.com/myriplane/pkg/utils"
	"github.com/spf13/cobra"
	"google.golang.org/protobuf/encoding/protojson"
)

// humanDuration returns a human-friendly description of a duration.
func humanDuration(d time.Duration) string {
	switch {
	case d < time.Minute:
		seconds := int(d.Seconds())
		if seconds == 1 {
			return "1 second"
		}
		return fmt.Sprintf("%d seconds", seconds)
	case d < time.Hour:
		minutes := int(d.Minutes())
		if minutes == 1 {
			return "1 minute"
		}
		return fmt.Sprintf("%d minutes", minutes)
	case d < 24*time.Hour:
		hours := int(d.Hours())
		if hours == 1 {
			return "1 hour"
		}
		return fmt.Sprintf("%d hours", hours)
	default:
		days := int(d.Hours() / 24)
		if days == 1 {
			return "1 day"
		}
		return fmt.Sprintf("%d days", days)
	}
}

// formatTime converts a Unix timestamp (in seconds) into a string of the format
// "15:04 Jan 2 (X ago)".
func formatTime(ts int64) string {
	t := time.Unix(0, ts)
	formatted := t.Format("15:04 Jan 2")
	now := time.Now()

	var relative string
	if now.After(t) {
		// t is in the past.
		d := now.Sub(t)
		relative = fmt.Sprintf("%s ago", humanDuration(d))
	} else {
		// t is in the future.
		d := t.Sub(now)
		relative = fmt.Sprintf("in %s", humanDuration(d))
	}
	return fmt.Sprintf("%s (%s)", formatted, relative)
}

// Display returns a neatly formatted string with each field on a separate line.
// Transcript is omitted.
func DisplayStatusTuple(s *statussvc.StatusResponseTuple) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("Uuid: %s\n", s.Uuid))

	if s.Status != nil {
		b.WriteString(fmt.Sprintf("Status: %d", s.Status.Status))
		switch s.Status.Status {
		case apireq.SUCCESS:
			b.WriteString(" (SUCCESS)")
		case apireq.SUCCESS_WITH_ERRORS:
			b.WriteString(" (SUCCESS_WITH_ERRORS)")
		case apireq.PENDING:
			b.WriteString(" (PENDING) ")
		case apireq.FAILED:
			b.WriteString(" (FAILED) ")
		default:
			b.WriteString(fmt.Sprintf(" (%d)", s.Status.Status))
		}
		b.WriteString("\n")
		if len(s.ApiError) > 0 {
			b.WriteString("Errors:\n")
			b.WriteString(fmt.Sprintf("\t%s\n", s.ApiError))
		}
		b.WriteString(fmt.Sprintf("Submitted: %s\n", formatTime(s.Status.Submitted)))
		if s.Status.Completed != 0 {
			b.WriteString(fmt.Sprintf("Completed: %s (in %s)\n", formatTime(s.Status.Completed), humanDuration(time.Duration(s.Status.Completed-s.Status.Submitted))))
		}
		b.WriteString(fmt.Sprintf("Data: %s\n", s.Status.Data))
	} else {
		b.WriteString("Status: nil\n")
	}
	return b.String()
}

func CmdStatusWithAuth(cmd *cobra.Command, args []string) error {
	// if len(args) < 1 {
	// 	return fmt.Errorf("need a username")
	// }
	// username := args[0]

	SetLogLevel()
	conf := config.GetCtlConfig()
	logcmd := log.GetSubLogger("status")

	log.Debugf("Sanity check: in CmdmandStatusWithAuth %+v", args)
	//	var noconfig bool
	readerr, processerr := config.GetCtlConfigStatus()
	if readerr != nil {
		logcmd.Errorf("Config read error: %v", readerr)
		fmt.Fprintf(os.Stderr, "Is a config setup? Use init.\n")
		os.Exit(2)
		//		log.Warnf("Error reading config file: %v", readerr)
	}
	if processerr != nil {
		log.Errorf("Error processing config file: %v", processerr)
		os.Exit(2)
	}

	if conf.APIUrl == "" {
		fmt.Printf("Need API URL. Have your ran config?\n")
		os.Exit(2)
	}

	if config.GetCtlRuntimeConfig().LoginAdmin {
		fmt.Printf("Logging in as admin\n")
	} else {
		fmt.Printf("Logging in as user\n")
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(config.GetCtlRuntimeConfig().Timeout)*time.Second)
	defer cancel()

	// make a reqfactory
	//	reqfactory, err := request.NewReqFactory(opts...)
	reqfactory, err := GetReqFactoryForConfig()
	if err != nil {
		err = fmt.Errorf("could not create request: %v", err)
		return err
	}

	var subcmd string
	if len(args) > 0 {
		subcmd = args[0]
	}

	switch subcmd {
	case "req":
		if len(args) < 2 {
			fmt.Printf("Usage: %s status req [ID[,ID...]]\n", os.Args[0])
			fmt.Printf("need one or more request IDs. Can be a comma separated list\n")
			os.Exit(2)
		}
		idlist := strings.Split(args[1], ",")

		statusdat := &statussvc.GetAPIReqStatusRequest{}
		statusdat.Uuids = idlist

		if config.GetCtlRuntimeConfig().GrpcIfPossible {
			grpcaddr := config.CtlBaseURL()
			logcmd.Debugf("Connecting to GRPC @ %s", grpcaddr)
			grpcconn, err := reqfactory.GetGRPCConn(grpcaddr)
			if err != nil {
				logcmd.Errorf("Error creating grpc connection: %v", err)
				return err
			}
			defer func() { _ = grpcconn.Close() }()

			// svc := authsvc.NewAuthServiceClient(grpcconn)
			// res, err := svc.LoginOIDC(ctx, &logindat)
			var res *statussvc.GetAPIReqStatusResponse
			svc := statussvc.NewStatusServiceClient(grpcconn)
			if reqfactory.HaveAuth() {
				res, err = svc.GetAPIReqStatus(ctx, statusdat)
			} else {
				fmt.Fprintf(os.Stderr, "Need auth credentials. Have you logged in?\n")
				os.Exit(2)
			}

			if err != nil {
				logcmd.Errorf("Error sending request: %v", err)
				return err
			}
			logcmd.Debugf("response: %+v", res)
			if res.Error != nil {
				fmt.Printf("API returned an error: %s", *res.Error)
			}
			for n, reqstatus := range res.Status {
				fmt.Printf("Status(%d): %s\n", n, DisplayStatusTuple(reqstatus))
				if reqstatus.Status != nil {
					if config.GetCtlConfig().Verbose > 0 && reqstatus.Status.Transcript != nil {
						adap := apiobjects.TranscriptAttach(reqstatus.Status.Transcript)
						if config.GetCtlConfig().Color {
							fmt.Printf("  Transcript: %s\n", adap.PrettyStringANSI())
						} else {
							fmt.Printf("  Transcript: %s\n", adap.PrettyString())
						}
					}
				}
			}
		} else {
			// send the request
			var resp *http.Response
			if reqfactory.HaveAuth() {
				resp, err = reqfactory.Send(ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "status", "apireq"), statusdat)
			} else {
				fmt.Fprintf(os.Stderr, "Need auth credentials. Have you logged in?\n")
				os.Exit(2)
			}

			if err != nil {
				logcmd.Errorf("Error sending request: %v", err)
				return err
			}
			if resp.StatusCode != http.StatusOK {
				logcmd.Errorf("Error on request. %s\n%v", resp.Status, resp.Body)
			} else {
				var respinfo statussvc.GetAPIReqStatusResponse
				if resp.Body != nil {
					bodyb, err := utils.ReadCloserToBytes(resp.Body)
					if err != nil {
						logcmd.Errorf("Error reading response: %v", err)
						return fmt.Errorf("error reading response: %v", err)
					}

					err = protojson.Unmarshal(bodyb, &respinfo)
					if err != nil {
						logcmd.Errorf("Error unmarshalling response: %v", err)
						return err
					}
					if respinfo.Error != nil {
						logcmd.Errorf("Got error back: %s", *respinfo.Error)
					}
					for n, reqstatus := range respinfo.Status {
						fmt.Printf("Status(%d): %s\n", n, DisplayStatusTuple(reqstatus))
						if config.GetCtlConfig().Verbose > 0 && reqstatus.Status != nil && reqstatus.Status.Transcript != nil {
							adap := apiobjects.TranscriptAttach(reqstatus.Status.Transcript)
							if config.GetCtlConfig().Color {
								fmt.Printf("  Transcript: %s\n", adap.PrettyStringANSI())
							} else {
								fmt.Printf("  Transcript: %s\n", adap.PrettyString())
							}
						}
					}

				}
			}
		}
	case "test-req":
		if len(args) < 3 {
			fmt.Printf("Need a request string: test-req [some-test-val] [milliseconds]\n")
			os.Exit(2)
		}
		ms, err := strconv.ParseInt(args[2], 10, 64)
		if err != nil {
			fmt.Printf("Second argument be a number\n")
			os.Exit(2)
		}
		// do it as grpc or REST
		statusdat := &statussvc.DoAPIReqTestRequest{
			SomeValue:      args[1],
			TimeoutForTest: ms,
		}

		if config.GetCtlConfig().Debug {
			fmt.Printf("Request: \n")
			// Create a custom configuration with a tab as the indent character
			c := spew.ConfigState{
				Indent:                  "\t",
				DisableCapacities:       true,
				DisablePointerAddresses: true,
			}
			c.Dump(statusdat)
		}

		if config.GetCtlRuntimeConfig().GrpcIfPossible {
			grpcaddr := config.CtlBaseURL()
			logcmd.Debugf("Connecting to GRPC @ %s", grpcaddr)
			grpcconn, err := reqfactory.GetGRPCConn(grpcaddr)
			if err != nil {
				logcmd.Errorf("Error creating grpc connection: %v", err)
				return err
			}
			defer func() { _ = grpcconn.Close() }()

			// svc := authsvc.NewAuthServiceClient(grpcconn)
			// res, err := svc.LoginOIDC(ctx, &logindat)
			var res *statussvc.DoAPIReqTestResponse
			svc := statussvc.NewStatusServiceClient(grpcconn)
			if reqfactory.HaveAuth() {
				res, err = svc.DoAPIReqTest(ctx, statusdat)
			} else {
				fmt.Fprintf(os.Stderr, "Need auth credentials. Have you logged in?\n")
				os.Exit(2)
			}

			if err != nil {
				logcmd.Errorf("Error sending request: %v", err)
				return err
			}
			logcmd.Debugf("response: %+v", res)
			fmt.Printf("test uuid: %s\n", res.Uuid)
		} else {
			// send the request
			var resp *http.Response
			if reqfactory.HaveAuth() {
				resp, err = reqfactory.Send(ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "status", "apireqtest"), statusdat)
			} else {
				fmt.Fprintf(os.Stderr, "Need auth credentials. Have you logged in?\n")
				os.Exit(2)
			}

			if err != nil {
				logcmd.Errorf("Error sending request: %v", err)
				return err
			}
			if resp.StatusCode != http.StatusOK {
				logcmd.Errorf("Error on request. %s\n%v", resp.Status, resp.Body)
			} else {
				var respinfo statussvc.GetAPIReqStatusResponse
				if resp.Body != nil {

					bodyb, err := utils.ReadCloserToBytes(resp.Body)
					if err != nil {
						logcmd.Errorf("Error reading response: %v", err)
						return fmt.Errorf("error reading response: %v", err)
					}

					err = json.Unmarshal(bodyb, &respinfo)
					if err != nil {
						logcmd.Errorf("Error unmarshalling response: %v", err)
						return err
					}
					if respinfo.Error != nil {
						logcmd.Errorf("Got error back: %s", *respinfo.Error)
					}
					for _, t := range respinfo.Status {
						DisplayStatusTuple(t)
					}

					// if respinfo.Error != nil {
					// 	logcmd.Errorf("Got error back: %s", *respinfo.Error)
					// }
					// if respinfo.Status != nil {
					// 	fmt.Printf("Status: %s\n", respinfo.Status)
					// }
					// for _, reqstatus := range respinfo.Status {
					// 	fmt.Printf("test uuid: %s\n", reqstatus.Uuid)
					// 	if reqstatus.Error != nil {
					// 		fmt.Printf("Error: %s\n", *reqstatus.Error)
					// 	}
					// }

				}

			}
		}

	case "":

		// do it as grpc or REST
		statusdat := &statussvc.GetStatusRequest{}

		if config.GetCtlRuntimeConfig().GrpcIfPossible {
			grpcaddr := config.CtlBaseURL()
			logcmd.Debugf("Connecting to GRPC @ %s", grpcaddr)
			grpcconn, err := reqfactory.GetGRPCConn(grpcaddr)
			if err != nil {
				logcmd.Errorf("Error creating grpc connection: %v", err)
				return err
			}
			defer func() { _ = grpcconn.Close() }()

			// svc := authsvc.NewAuthServiceClient(grpcconn)
			// res, err := svc.LoginOIDC(ctx, &logindat)
			var res *statussvc.GetStatusResponse
			svc := statussvc.NewStatusServiceClient(grpcconn)
			if reqfactory.HaveAuth() {
				//				fmt.Printf("Have auth\n")
				res, err = svc.GetStatusWithAuth(ctx, statusdat)
			} else {
				//				fmt.Printf("No auth\n")
				res, err = svc.GetStatus(ctx, statusdat)
			}

			if err != nil {
				logcmd.Errorf("Error sending request: %v", err)
				return err
			}
			logcmd.Debugf("response: %+v", res)
			if res.MyriId != nil {
				logcmd.Debugf("MyriId in response: '%s'", *res.MyriId)
			} else {
				logcmd.Debugf("MyriId in response: nil")
			}
			if res.Error != nil {
				fmt.Printf("API returned an error: %s", *res.Error)
			}
			fmt.Printf("Status: %s\n", res.Status)
			if res.Whoami != nil {
				fmt.Printf("Whoami: %s\n", *res.Whoami)
			}
			if res.MyriId != nil {
				fmt.Printf("MyriID: %s\n", *res.MyriId)
			}

		} else {
			// send the request
			var resp *http.Response
			if reqfactory.HaveAuth() {
				resp, err = reqfactory.Send(ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "status", "auth"), statusdat)
			} else {
				resp, err = reqfactory.Send(ctx, http.MethodPost, config.CtlAPIPath("api", "v1", "status", "ok"), statusdat)
			}

			if err != nil {
				logcmd.Errorf("Error sending request: %v", err)
				return err
			}
			if resp.StatusCode != http.StatusOK {
				logcmd.Errorf("Error on request. %s\n%v", resp.Status, resp.Body)
			} else {
				var respinfo statussvc.GetStatusResponse
				if resp.Body != nil {

					bodyb, err := utils.ReadCloserToBytes(resp.Body)
					if err != nil {
						logcmd.Errorf("Error reading response: %v", err)
						return fmt.Errorf("error reading response: %v", err)
					}

					err = json.Unmarshal(bodyb, &respinfo)
					if err != nil {
						logcmd.Errorf("Error unmarshalling response: %v", err)
						return err
					}
					if respinfo.Error != nil {
						logcmd.Errorf("Got error back: %s", *respinfo.Error)
					}
					if respinfo.Status != "" {
						if respinfo.MyriId != nil {
							logcmd.Debugf("HTTP MyriId in response: '%s'", *respinfo.MyriId)
						} else {
							logcmd.Debugf("HTTP MyriId in response: nil")
						}
						fmt.Printf("Status: %s\n", respinfo.Status)
						if respinfo.Whoami != nil {
							fmt.Printf("Whoami: %s\n", *respinfo.Whoami)
						}
						if respinfo.MyriId != nil {
							fmt.Printf("MyriID: %s\n", *respinfo.MyriId)
						}
					}
				}

			}
		}
	default:

		logcmd.Errorf("Unknown command: %s", subcmd)
		os.Exit(2)
	}

	return nil
}
