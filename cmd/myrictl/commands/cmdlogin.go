// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package commands

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/chzyer/readline"
	"github.com/myriplane/config"
	"github.com/myriplane/log"
	authsvc "github.com/myriplane/pkg/apispec/v1/auth"
	"github.com/myriplane/pkg/utils"
	"github.com/myriplane/pkg/utils/request"
	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"
)

// LoginOptions contains all the options needed for login
type LoginOptions struct {
	Username    string
	Password    string
	Provider    *config.ProviderLogin
	LoginType   string
	IsAdmin     bool
	ReqFactory  *request.ReqFactory
	Context     context.Context
	Logger      *log.Sublogger
	Config      *config.CtlConfig
	RuntimeOpts *config.CtlRunOpts
}

func updateUserAuthInConfig(provider string, providertype string, token string, username string) error {

	providerEntry := config.ProviderLogin{
		Provider:  provider,
		Token:     token,
		UserName:  username,
		LoginType: providertype,
	}

	// Marshal the struct to YAML
	bytesyaml, err := yaml.Marshal(providerEntry)
	if err != nil {
		return fmt.Errorf("error marshalling providerEntry: %s", err.Error())
	}

	// Parse the marshalled YAML into a Node
	var rawyaml yaml.Node
	err = yaml.Unmarshal(bytesyaml, &rawyaml)
	if err != nil {
		return fmt.Errorf("error unmarshalling intermediate YAML: %s", err.Error())
	}

	// rawyaml is a document node, we need the content (the actual mapping)
	if len(rawyaml.Content) > 0 {
		// update or create the auth entry:
		//                     auths:
		//                         - name: someprovider
		//                           token: some-token
		//                           username: some-username
		//                           logintype: some-logintype
		//                         ...

		// Pass the actual content node instead of the document node
		// The YAML library now avoids creating empty placeholders by default, which prevents the
		// unnecessary "- {}" entries in the configuration file
		err = utils.ModifyYamlFile(config.GetReadCtlConfigPath(), []string{"auths", "provider==" + provider}, rawyaml.Content[0], utils.WithAppend(true))
	} else {
		return fmt.Errorf("error: marshalled providerEntry node has no content")
	}

	if err != nil {
		return fmt.Errorf("error adding entry to YAML: %s", err.Error())
	}

	return nil
}

func getPass() (pass string, err error) {
	// First check for password in environment variable
	if envPass := os.Getenv("MYRICTL_PASS"); envPass != "" {
		return envPass, nil
	}

	runopts := config.GetCtlRuntimeConfig()

	fi, _ := os.Stdin.Stat()
	if runopts.HashFromStdin {
		if (fi.Mode() & os.ModeCharDevice) == 0 {
			reader := bufio.NewReader(os.Stdin)
			pass, _ = reader.ReadString('\n')
		} else {
			err = fmt.Errorf("error: stdin is empty")
			return
		}
	} else {
		l, err2 := readline.NewEx(&readline.Config{
			//				Prompt:          "\033[31m»\033[0m ",
			//				HistoryFile:     "/tmp/readline.tmp",
			//				AutoComplete:    completer,
			//				InterruptPrompt: "^C",
			//				EOFPrompt:       "exit",

			//				HistorySearchFold:   true,
			//				FuncFilterInputRune: filterInput,
		})
		if err2 != nil {
			err = fmt.Errorf("readline: %s", err2.Error())
			return
		}
		passb, err2 := l.ReadPassword("Password: ")
		if err2 != nil {
			err = fmt.Errorf("error with readline: %s", err2.Error())
		}
		pass = string(passb)
	}
	return
}

func validateConfig(conf *config.CtlConfig, logger *log.Sublogger) error {
	readerr, processerr := config.GetCtlConfigStatus()
	if readerr != nil {
		logger.Errorf("Config read error: %v", readerr)
		return fmt.Errorf("is a config setup? Use init")
	}
	if processerr != nil {
		return fmt.Errorf("error processing config file: %v", processerr)
	}

	if conf.APIUrl == "" {
		return fmt.Errorf("need API URL. Have you ran config?")
	}
	return nil
}

func createRequestFactory(conf *config.CtlConfig, runtimeOpts *config.CtlRunOpts, logger *log.Sublogger) (*request.ReqFactory, error) {
	var opts []request.MyriReqOpts

	if conf.ServerCertPath != "" {
		logger.Debugf("Using server cert: %s", conf.ServerCertPath)
		opts = append(opts, request.OptionServerCertPath(conf.ServerCertPath))
	}
	if conf.InsecureSkipVerify {
		logger.Warnf("Skipping SSL verification")
		opts = append(opts, request.OptionInsecureSkipVerify())
	}
	if conf.Debug {
		opts = append(opts, request.OptionDebuglevel(2))
	}
	if runtimeOpts.Timeout != 0 {
		if conf.Debug {
			logger.Debugf("Setting timeout to %d seconds", runtimeOpts.Timeout)
		}
		opts = append(opts, request.OptionTimeout(time.Duration(runtimeOpts.Timeout)*time.Second))
	}

	return request.NewReqFactory(opts...)
}

func handleAdminLogin(opts *LoginOptions) error {
	logindat := authsvc.LoginAdminRequest{
		Username: "root",
		Hash:     utils.GenerateMyriplaneNetworkPassHash(opts.Password),
	}

	if opts.RuntimeOpts.GrpcIfPossible {
		return handleAdminLoginGRPC(opts, &logindat)
	}
	return handleAdminLoginHTTP(opts, &logindat)
}

func handleAdminLoginGRPC(opts *LoginOptions, logindat *authsvc.LoginAdminRequest) error {
	grpcaddr := config.CtlBaseURL()
	opts.Logger.Debugf("Connecting to GRPC @ %s", grpcaddr)
	grpcconn, err := opts.ReqFactory.GetGRPCConn(grpcaddr)
	if err != nil {
		opts.Logger.Debugf("Error creating grpc connection: %v", err)
		return fmt.Errorf("error creating grpc connection: %v", err)
	}
	defer func() { _ = grpcconn.Close() }()

	svc := authsvc.NewAuthServiceClient(grpcconn)
	res, err := svc.LoginAdmin(opts.Context, logindat)
	if err != nil {
		opts.Logger.Debugf("Error sending request: %v", err)
		return fmt.Errorf("error sending request: %v", err)
	}

	if res.Admintoken == "" {
		errstr := "not provided"
		if res.Error != nil {
			errstr = *res.Error
		}
		opts.Logger.Debugf("Error logging in: %s", errstr)
		return fmt.Errorf("error logging in: %s", errstr)
	}

	if res.Admintoken != "" {
		opts.Logger.Infof("Login successful (grpc) %s", res.Admintoken)
	}

	err = updateAdminToken(res.Admintoken)
	if err != nil {
		opts.Logger.Debugf("Error updating admin token: %v", err)
	}
	return nil
}

func handleAdminLoginHTTP(opts *LoginOptions, logindat *authsvc.LoginAdminRequest) error {
	resp, err := opts.ReqFactory.Send(opts.Context, http.MethodPost, config.CtlAPIPath("api", "v1", "auth", "admin"), logindat)
	if err != nil {
		opts.Logger.Debugf("Error sending request: %v", err)
		return fmt.Errorf("error sending request: %v", err)
	}

	if resp.StatusCode != http.StatusOK {
		opts.Logger.Debugf("Error on request. %s\n%v", resp.Status, resp.Body)
		return fmt.Errorf("error on request: %s", resp.Status)
	}

	var respinfo authsvc.LoginAdminResponse
	if resp.Body != nil {
		bodyb, err := utils.ReadCloserToBytes(resp.Body)
		if err != nil {
			opts.Logger.Debugf("Error reading response: %v", err)
			return fmt.Errorf("error reading response: %v", err)
		}

		if err := json.Unmarshal(bodyb, &respinfo); err != nil {
			opts.Logger.Debugf("Error unmarshalling response: %v", err)
			return fmt.Errorf("error unmarshalling response: %v", err)
		}

		if respinfo.Admintoken == "" {
			errstr := "not provided"
			if respinfo.Error != nil {
				errstr = *respinfo.Error
			}
			opts.Logger.Debugf("Error logging in: %s", errstr)
			return fmt.Errorf("error logging in: %s", errstr)
		}

		if respinfo.Admintoken != "" {
			opts.Logger.Infof("Login successful: %s", respinfo.Admintoken)
		}
	}

	err = updateAdminToken(respinfo.Admintoken)
	if err != nil {
		opts.Logger.Debugf("Error updating admin token: %v", err)
	}
	return err
}

func updateAdminToken(token string) error {
	return utils.ModifyYamlFile(config.GetReadCtlConfigPath(), []string{"token_admin"}, &yaml.Node{
		Kind:  yaml.ScalarNode,
		Value: token,
	})
}

func handleUserLogin(opts *LoginOptions) error {
	switch opts.LoginType {
	case "password":
		return handleUserPasswordLogin(opts)
	case "redirectcode":
		return handleUserRedirectLogin(opts)
	default:
		return fmt.Errorf("unsupported login type: %s", opts.LoginType)
	}
}

func handleUserPasswordLogin(opts *LoginOptions) error {
	if !strings.HasPrefix(opts.Config.APIUrl, "https://") {
		return fmt.Errorf("myriplane API URL is not using TLS, cannot do password login without TLS")
	}

	logindat := authsvc.LoginWithSecretRequest{
		Identity: opts.Username,
		Secret:   opts.Password,
	}

	if opts.RuntimeOpts.AsTenant != "" {
		logindat.TenantId = &opts.RuntimeOpts.AsTenant
	}

	if opts.RuntimeOpts.WithClientId != "" {
		logindat.ClientId = &opts.RuntimeOpts.WithClientId
	}

	if opts.Provider != nil {
		logindat.Provider = opts.Provider.Provider
	}

	if opts.RuntimeOpts.GrpcIfPossible {
		return handleUserPasswordLoginGRPC(opts, &logindat)
	}
	return handleUserPasswordLoginHTTP(opts, &logindat)
}

func handleUserPasswordLoginGRPC(opts *LoginOptions, logindat *authsvc.LoginWithSecretRequest) error {
	grpcaddr := config.CtlBaseURL()
	opts.Logger.Debugf("Connecting to GRPC @ %s", grpcaddr)
	grpcconn, err := opts.ReqFactory.GetGRPCConn(grpcaddr)
	if err != nil {
		opts.Logger.Debugf("Error creating grpc connection: %v", err)
		return fmt.Errorf("error creating grpc connection: %v", err)
	}
	defer func() { _ = grpcconn.Close() }()

	authsvcclient := authsvc.NewAuthServiceClient(grpcconn)
	resp, err := authsvcclient.LoginWithSecret(opts.Context, logindat)
	if err != nil {
		opts.Logger.Debugf("Error sending request: %v", err)
		return fmt.Errorf("error sending request: %v", err)
	}

	if resp.Token == "" {
		if resp.Error != nil {
			opts.Logger.Debugf("Error logging in: %s", *resp.Error)
			return fmt.Errorf("error logging in: %s", *resp.Error)
		}
		opts.Logger.Debugf("Error logging in: no token provided")
		return fmt.Errorf("error logging in: no token provided")
	}

	if resp.Token != "" {
		opts.Logger.Infof("Login successful (grpc)")
	}

	err = updateUserAuthInConfig(resp.Provider, opts.LoginType, resp.Token, opts.Username)
	if err != nil {
		opts.Logger.Debugf("Error updating config file: %v", err)
	}
	return err
}

func handleUserPasswordLoginHTTP(opts *LoginOptions, logindat *authsvc.LoginWithSecretRequest) error {
	httpresp, err := opts.ReqFactory.Send(opts.Context, http.MethodPost, config.CtlAPIPath("api", "v1", "auth", "secret"), logindat)
	if err != nil {
		opts.Logger.Debugf("Error sending request: %v", err)
		return fmt.Errorf("error sending request: %v", err)
	}

	if httpresp.StatusCode != http.StatusOK {
		opts.Logger.Debugf("Error on request. %s\n%v", httpresp.Status, httpresp.Body)
		return fmt.Errorf("error on request: %s", httpresp.Status)
	}

	var resp authsvc.LoginWithSecretResponse
	if httpresp.Body != nil {
		bodyb, err := utils.ReadCloserToBytes(httpresp.Body)
		if err != nil {
			opts.Logger.Debugf("Error reading response: %v", err)
			return fmt.Errorf("error reading response: %v", err)
		}

		if err := json.Unmarshal(bodyb, &resp); err != nil {
			opts.Logger.Debugf("Error unmarshalling response: %v", err)
			return fmt.Errorf("error unmarshalling response: %v", err)
		}

		if resp.Token == "" {
			errstr := "not provided"
			if resp.Error != nil {
				errstr = *resp.Error
			}
			opts.Logger.Debugf("Error logging in: %s", errstr)
			return fmt.Errorf("error logging in: %s", errstr)
		}

		if resp.Token != "" {
			opts.Logger.Infof("Login successful (http)")
		}
	}

	err = updateUserAuthInConfig(resp.Provider, opts.LoginType, resp.Token, opts.Username)
	if err != nil {
		opts.Logger.Debugf("Error updating config file: %v", err)
	}
	return err
}

func handleUserRedirectLogin(opts *LoginOptions) error {
	// rndcode, err := utils.GenerateBase64RandomStringNoPadding(16)
	// if err != nil {
	// 	return err
	// }

	// logindat := authsvc.LoginOIDCRequest{
	// 	Username:     provider.UserName,
	// 	Onetimetoken: rndcode,
	// }

	return fmt.Errorf("redirect code login not implemented")
}

func determineLoginType(provider *config.ProviderLogin, runtimeType string) string {
	if runtimeType != "" {
		return runtimeType
	}

	if provider != nil && provider.LoginType != "" {
		return provider.LoginType
	}

	// Smart defaults based on provider
	// if we have 'provider' at least set in the config file
	if provider != nil {
		switch provider.Provider {
		case "keycloak", "keycloak-pw":
			return "password"
		case "dex":
			return "redirectcode"
		}
	}

	return "password"
}

// init will initialize a myrictl to talk to the myriplane API
// this is the first command ran if myrictl was just installed
// CmdLogin handles the login command for myrictl
func CmdLogin(cmd *cobra.Command, args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("need a username")
	}

	SetLogLevel()
	conf := config.GetCtlConfig()
	logger := log.GetSubLogger("login")
	runtimeOpts := config.GetCtlRuntimeConfig()

	if runtimeOpts.LoginAdmin || args[0] == "admin" {
		fmt.Printf("Logging in as admin\n")
	} else {
		fmt.Printf("Logging in as user\n")
	}

	if conf.Debug {
		logger.Debugf("Login attempt for user: %s", args[0])
	}

	if err := validateConfig(conf, logger); err != nil {
		logger.Debugf("Config validation error: %v", err)
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(runtimeOpts.Timeout)*time.Second*3)
	defer cancel()

	reqFactory, err := createRequestFactory(conf, runtimeOpts, logger)
	if err != nil {
		logger.Debugf("Error creating request factory: %v", err)
		return fmt.Errorf("error creating request factory: %v", err)
	}

	username := args[0]
	isAdmin := username == "admin"

	// Get password if needed
	var password string
	if isAdmin || runtimeOpts.LoginType == "password" {
		pass, err := getPass()
		if err != nil {
			logger.Debugf("Error getting password: %v", err)
			return err
		}
		if len(pass) < 1 {
			logger.Debugf("Password is empty")
			return fmt.Errorf("password is empty")
		}
		password = pass
		defer func() {
			// Clear sensitive data
			password = ""
			pass = ""
		}()
	}

	// Determine provider and login type for user login
	var provider *config.ProviderLogin
	if !isAdmin {
		if len(runtimeOpts.LoginProvider) == 0 {
			if len(conf.Auths) > 0 {
				provider = &conf.Auths[0]
			} else {
				fmt.Printf("No provider set. Asking server to use default provider.\n")
			}
			// else we don't have a provider set - but that's
			// ok. we will run with the defaults and see if
			// the server has a provider which will work.
		} else {
			for _, p := range conf.Auths {
				if p.Provider == runtimeOpts.LoginProvider {
					provider = &p
					break
				}
			}
		}
	}

	loginType := determineLoginType(provider, runtimeOpts.LoginType)

	opts := &LoginOptions{
		Username:    username,
		Password:    password,
		Provider:    provider,
		LoginType:   loginType,
		IsAdmin:     isAdmin,
		ReqFactory:  reqFactory,
		Context:     ctx,
		Logger:      logger,
		Config:      conf,
		RuntimeOpts: runtimeOpts,
	}

	if isAdmin {
		return handleAdminLogin(opts)
	}
	return handleUserLogin(opts)
}
