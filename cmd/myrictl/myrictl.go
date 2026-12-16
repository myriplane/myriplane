// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 Authors of Myriplane

package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/myriplane/cmd/myrictl/commands"
	"github.com/myriplane/config"
	"github.com/myriplane/log"
	"github.com/spf13/cobra"
	"go.izuma.io/conftagz"
)

var Version string
var BuildTime string
var outputFormat string

func main() {
	logmain := log.GetSubLogger("main")
	var getVersion bool

	rootCmd := &cobra.Command{
		Use:   "myrictl",
		Short: "myrictl CLI",
		RunE: func(cmd *cobra.Command, args []string) error {
			if getVersion {
				fmt.Printf("Version: %s\n", Version)
				fmt.Printf("Build time: %s\n", BuildTime)
				fmt.Printf("myriplane lib: %s\n", config.Version)
			}

			return nil
		},
	}

	rootCmd.PersistentFlags().BoolVar(&getVersion, "version", false, "Get version of binary.")

	newClusterTemplateCmd := &cobra.Command{
		Use:   "new-cluster-template",
		Short: "generates YAML to be used for setting up a new cluster manually",
		RunE: func(cmd *cobra.Command, args []string) error {
			// logrun := log.GetSubLogger("run")
			config.ReportAndExitOnInvalidConfig()
			conf := config.GetCtlConfig()

			fmt.Printf("Config is: %+v\n", conf)
			if len(args) != 0 {
				return errors.New("surplus arguments provided")
			}

			return nil
		},
	}

	getCmd := &cobra.Command{
		Use:   "get",
		Short: "Display one or many resources.",
		RunE:  commands.CmdGet,
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			return []string{"pods", "md", "vc", "cluster", "tenant"}, cobra.ShellCompDirectiveNoFileComp
		},
	}

	getCmd.PersistentFlags().StringVarP(&outputFormat, "output", "o", "", "Output format. Can be 'wide', 'json', or 'yaml'.")
	getPodsCmd := &cobra.Command{
		Use:   "pods",
		Short: "get pods",
		RunE:  commands.CmdGetPods,
	}
	// add in 'get pods' command
	getCmd.AddCommand(getPodsCmd)

	getClustersCmd := &cobra.Command{
		Use:     "clusters",
		Short:   "List all clusters",
		Aliases: []string{"cluster", "cl"},
		RunE:    commands.CmdGetClusters,
	}

	getCmd.AddCommand(getClustersCmd)

	getVirtualClustersCmd := &cobra.Command{
		Use:     "virtualclusters",
		Short:   "List all virtualclusters",
		Aliases: []string{"virtualcluster", "vc"},
		RunE:    commands.CmdGetVirtualClusters,
	}

	getCmd.AddCommand(getVirtualClustersCmd)

	getMetaDeploymentsCmd := &cobra.Command{
		Use:     "metadeployments",
		Short:   "List all metadeployment",
		Aliases: []string{"metadeployment", "md"},
		RunE:    commands.CmdGetMetaDeployments,
	}

	getCmd.AddCommand(getMetaDeploymentsCmd)

	getTenantsCmd := &cobra.Command{
		Use:     "tenants",
		Short:   "List all tenants",
		Aliases: []string{"tenant", "tnt"},
		RunE:    commands.CmdGetTenants,
	}
	getCmd.AddCommand(getTenantsCmd)

	importClusterCmd := &cobra.Command{
		Use:   "import-cluster [kubeconfig-file ...]",
		Short: "import a cluster into myriplane",
		RunE:  commands.CmdClusterImport,
	}

	initCmd := &cobra.Command{
		Use:   "init",
		Short: "initialize myrictl",
		RunE:  commands.InitCmd,
	}

	loginCmd := &cobra.Command{
		Use:   "login [admin|user@domain.com]",
		Short: "login to myriplane",
		Args:  cobra.ExactArgs(1),
		RunE:  commands.CmdLogin,
	}
	statusCmd := &cobra.Command{
		Use:   "status {test-req|req}",
		Short: "get status of myriplane",
		RunE:  commands.CmdStatusWithAuth,
		ValidArgsFunction: func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
			return []string{"test-req", "req", ""}, cobra.ShellCompDirectiveNoFileComp
		},
	}

	versionCmd := &cobra.Command{
		Use:   "version",
		Short: "Dumps version and build",
		RunE: func(cmd *cobra.Command, args []string) error {
			return commands.CmdVersion(cmd, Version, BuildTime, args)
		},
	}

	listClustersCmd := &cobra.Command{
		Use:   "list-clusters",
		Short: "list clusters in myriplane",
		RunE:  commands.CmdListClusters,
	}

	deleteClusterCmd := &cobra.Command{
		Use:   "delete-cluster [cluster-id]",
		Short: "delete a cluster from myriplane",
		RunE:  commands.CmdDeleteClusters,
	}

	createTenantCmd := &cobra.Command{
		Use:   "create-tenant [tenant-name]",
		Short: "create a tenant in myriplane",
		RunE:  commands.CmdCreateTenant,
	}

	createUserCmd := &cobra.Command{
		Use:   "create-user [identity]",
		Short: "create a user in myriplane",
		RunE:  commands.CmdCreateUser,
	}

	deleteTenantCmd := &cobra.Command{
		Use:   "delete-tenant [tenant-id]",
		Short: "delete a tenant from myriplane",
		RunE:  commands.CmdDeleteTenant,
	}

	deleteUserCmd := &cobra.Command{
		Use:   "delete-user [identity]",
		Short: "delete a user from myriplane",
		RunE:  commands.CmdDeleteUser,
	}

	listTenantsCmd := &cobra.Command{
		Use:   "list-tenants",
		Short: "list tenants in myriplane",
		RunE:  commands.CmdListTenants,
	}
	listUsersCmd := &cobra.Command{
		Use:   "list-users",
		Short: "list users in myriplane",
		RunE:  commands.CmdListUsers,
	}
	listMDCmd := &cobra.Command{
		Use:   "list-md",
		Short: "list meta deployments in myriplane",
		RunE:  commands.CmdListMD,
	}
	applyCmd := &cobra.Command{
		Use:   "apply",
		Short: "apply config",
		RunE:  commands.CmdApply,
	}
	deleteCmd := &cobra.Command{
		Use:   "delete",
		Short: "delete an object or remove a config",
		RunE:  commands.CmdDelete,
	}
	deleteVc := &cobra.Command{
		Use:   "delete-vc",
		Short: "delete virtual cluster",
		RunE:  commands.CmdDeleteVC,
	}
	deleteMDCmd := &cobra.Command{
		Use:   "delete-md [tenant-name] [md-name]",
		Short: "delete a MetaDeployment by tenant and name",
		Args:  cobra.ExactArgs(2),
		RunE:  commands.CmdDeleteMD,
	}
	getEnvCmd := &cobra.Command{
		Use:   "get-env",
		Short: "get environment variables",
		RunE:  commands.CmdGetEnv,
	}
	exportTenantKubeconfigCmd := &cobra.Command{
		Use:   "export-tenant-kubeconfig [name:NAME]|[uuid:UUID] ...",
		Short: "export kubeconfig for tenant",
		RunE:  commands.CmdExportTenantKubeconfig,
	}
	tenantvcshellCmd := &cobra.Command{
		Use:   "tenant-shell [[name:NAME]|[uuid:UUID]].[cluster-id]{.[vc-name]}",
		Short: "start a subshell with KUBECONFIG set to the tenant's virtual cluster kubeconfig",
		RunE:  commands.CmdTenantVCShell,
	}

	contextShellCmd := &cobra.Command{
		Use:     "contexts",
		Short:   "Switch to a Kubernetes context",
		Aliases: []string{"context", "ctx"},
		RunE:    commands.CmdContextShell,
	}

	contextShellCmd.Flags().StringP("tenant", "t", "", "Tenant name")
	_ = contextShellCmd.MarkFlagRequired("tenant")
	contextShellCmd.Flags().StringP("cluster", "", "", "Cluster name")

	listVcsCmd := &cobra.Command{
		Use:   "list-vcs",
		Short: "list virtual clusters in myriplane",
		RunE:  commands.CmdListVcs,
	}
	listVcsCmd.Flags().BoolP("verbose", "v", false, "Show verbose logs (hook runs, deployment logs)")

	// use exported command with flags defined in commands package
	modifyVcnpCmd := commands.ModifyVcnpCmd

	labelCmd := &cobra.Command{
		Use:   "label",
		Short: "Set or remove labels on platform resources",
	}
	labelCmd.AddCommand(commands.LabelClusterCmd)

	conftagz.RegisterCobraCmd("root", rootCmd)
	conftagz.RegisterCobraCmd("import-cluster", importClusterCmd)
	conftagz.RegisterCobraCmd("new-cluster-template", newClusterTemplateCmd)
	conftagz.RegisterCobraCmd("init", initCmd)
	conftagz.RegisterCobraCmd("login", loginCmd)
	conftagz.RegisterCobraCmd("version", versionCmd)
	conftagz.RegisterCobraCmd("status", statusCmd)
	conftagz.RegisterCobraCmd("list-clusters", listClustersCmd)
	conftagz.RegisterCobraCmd("list-md", listMDCmd)
	conftagz.RegisterCobraCmd("delete-cluster", deleteClusterCmd)
	conftagz.RegisterCobraCmd("create-tenant", createTenantCmd)
	conftagz.RegisterCobraCmd("create-user", createUserCmd)
	conftagz.RegisterCobraCmd("delete-tenant", deleteTenantCmd)
	conftagz.RegisterCobraCmd("delete-user", deleteUserCmd)
	conftagz.RegisterCobraCmd("list-tenants", listTenantsCmd)
	conftagz.RegisterCobraCmd("list-users", listUsersCmd)
	conftagz.RegisterCobraCmd("apply", applyCmd)
	conftagz.RegisterCobraCmd("delete", deleteCmd)
	conftagz.RegisterCobraCmd("delete-vc", deleteVc)
	conftagz.RegisterCobraCmd("delete-md", deleteMDCmd)
	conftagz.RegisterCobraCmd("get-env", getEnvCmd)
	conftagz.RegisterCobraCmd("export-tenant-kubeconfig", exportTenantKubeconfigCmd)
	conftagz.RegisterCobraCmd("tenant-shell", tenantvcshellCmd)
	conftagz.RegisterCobraCmd("contexts", contextShellCmd)
	conftagz.RegisterCobraCmd("list-vcs", listVcsCmd)
	conftagz.RegisterCobraCmd("get", getCmd)
	conftagz.RegisterCobraCmd("modify-vcnp", modifyVcnpCmd)
	conftagz.RegisterCobraCmd("label", labelCmd)

	rootCmd.AddCommand(newClusterTemplateCmd)
	rootCmd.AddCommand(initCmd)
	rootCmd.AddCommand(loginCmd)
	rootCmd.AddCommand(versionCmd)
	rootCmd.AddCommand(statusCmd)
	rootCmd.AddCommand(importClusterCmd)
	rootCmd.AddCommand(listClustersCmd)
	rootCmd.AddCommand(deleteClusterCmd)
	rootCmd.AddCommand(createTenantCmd)
	rootCmd.AddCommand(createUserCmd)
	rootCmd.AddCommand(deleteTenantCmd)
	rootCmd.AddCommand(deleteUserCmd)
	rootCmd.AddCommand(listTenantsCmd)
	rootCmd.AddCommand(listUsersCmd)
	rootCmd.AddCommand(listMDCmd)
	rootCmd.AddCommand(applyCmd)
	rootCmd.AddCommand(getCmd)
	rootCmd.AddCommand(deleteCmd)
	rootCmd.AddCommand(deleteVc)
	rootCmd.AddCommand(deleteMDCmd)
	rootCmd.AddCommand(getEnvCmd)
	rootCmd.AddCommand(exportTenantKubeconfigCmd)
	rootCmd.AddCommand(tenantvcshellCmd)
	rootCmd.AddCommand(contextShellCmd)
	rootCmd.AddCommand(listVcsCmd)
	rootCmd.AddCommand(modifyVcnpCmd)
	rootCmd.AddCommand(labelCmd)

	err := config.PreProcessCtlConfigFiles()
	if err != nil {
		log.Fatalf("Unexpected error on config.PreProcessCltConfigFiles(): %v", err)
		os.Exit(2)
	}
	err = config.PreProcessCtlRunConfig()
	if err != nil {
		log.Fatalf("Unexpected error on config.PreProcessRunConfig(): %v", err)
		os.Exit(2)
	}
	err = config.PreProcessCtlConfig()
	if err != nil {
		log.Fatalf("Unexpected error on config.PreProcessCtlConfig(): %v", err)
		os.Exit(2)
	}

	_ = getCmd.ParseFlags(os.Args)
	_ = importClusterCmd.ParseFlags(os.Args)
	_ = statusCmd.ParseFlags(os.Args)
	_ = loginCmd.ParseFlags(os.Args)
	_ = versionCmd.ParseFlags(os.Args)
	_ = newClusterTemplateCmd.ParseFlags(os.Args)
	_ = initCmd.ParseFlags(os.Args)
	_ = rootCmd.ParseFlags(os.Args)
	_ = listClustersCmd.ParseFlags(os.Args)
	_ = listMDCmd.ParseFlags(os.Args)
	_ = deleteClusterCmd.ParseFlags(os.Args)
	_ = createTenantCmd.ParseFlags(os.Args)
	_ = createUserCmd.ParseFlags(os.Args)
	_ = deleteTenantCmd.ParseFlags(os.Args)
	_ = deleteUserCmd.ParseFlags(os.Args)
	_ = listTenantsCmd.ParseFlags(os.Args)
	_ = listUsersCmd.ParseFlags(os.Args)
	_ = applyCmd.ParseFlags(os.Args)
	_ = deleteCmd.ParseFlags(os.Args)
	_ = deleteVc.ParseFlags(os.Args)
	_ = deleteMDCmd.ParseFlags(os.Args)
	_ = exportTenantKubeconfigCmd.ParseFlags(os.Args)
	_ = tenantvcshellCmd.ParseFlags(os.Args)
	_ = contextShellCmd.ParseFlags(os.Args)
	_ = listVcsCmd.ParseFlags(os.Args)
	_ = getEnvCmd.ParseFlags(os.Args)
	_ = modifyVcnpCmd.ParseFlags(os.Args)
	_ = labelCmd.ParseFlags(os.Args)
	_ = commands.LabelClusterCmd.ParseFlags(os.Args)
	// err = rootCmd.ParseFlags(os.Args)
	// if err != nil {
	// 	if pflag.ErrHelp == err {
	// 		rootCmd.Help()
	// 		os.Exit(0)
	// 	}
	// 	log.Fatalf("Unexpected error on ParseFlags(os.Args): %v", err)
	// 	os.Exit(2)
	// }

	_ = config.ProcessCtlConfig()

	err = rootCmd.Execute()
	if err != nil {
		logmain.Errorf("Error with c.Execute(): %v", err)
	}

}
