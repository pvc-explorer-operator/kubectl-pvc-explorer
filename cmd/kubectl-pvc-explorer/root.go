package kubectl_pvc_explorer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/client"
	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/commands"
	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/config"
	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/logging"
	"github.com/pvc-explorer-operator/kubectl-pvc-explorer/internal/update"
	"github.com/spf13/cobra"
	"k8s.io/client-go/tools/clientcmd"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"

	k8sClient *client.K8sClient
	k8sOnce   sync.Once
	k8sErr    error

	appConfig = &config.Config{}
)

func resolveKubeconfigPath(flagPath string, cfg *config.Config) string {
	if flagPath != "" {
		return flagPath
	}
	if cfg != nil {
		return cfg.Kubeconfig
	}
	return ""
}

func resolveContextName(flagContext string, cfg *config.Config) string {
	if flagContext != "" {
		return flagContext
	}
	if cfg != nil {
		return cfg.Context
	}
	return ""
}

func resolveUpdateCheck(cfg *config.Config, noUpdateCheck bool) bool {
	if noUpdateCheck {
		return false
	}
	return cfg.UpdateCheckEnabled()
}

func maybeNotifyUpdate(cmd *cobra.Command) {
	noUpdateCheck, _ := cmd.Flags().GetBool("no-update-check")
	if !resolveUpdateCheck(appConfig, noUpdateCheck) {
		return
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), update.DefaultTimeout)
	defer cancel()
	_, _ = update.Notify(ctx, version, update.Options{Out: cmd.ErrOrStderr()})
}

func resolveVerbose(cfg *config.Config, verboseFlag, debugFlag bool) bool {
	if verboseFlag || debugFlag {
		return true
	}
	return cfg != nil && cfg.Verbose
}

func newKubeConfig(kubeconfigPath, contextName string) clientcmd.ClientConfig {
	loadingRules := clientcmd.NewDefaultClientConfigLoadingRules()
	if kubeconfigPath != "" {
		loadingRules.ExplicitPath = kubeconfigPath
	}
	configOverrides := &clientcmd.ConfigOverrides{}
	if contextName != "" {
		configOverrides.CurrentContext = contextName
	}
	return clientcmd.NewNonInteractiveDeferredLoadingClientConfig(loadingRules, configOverrides)
}

func getK8sClient() (*client.K8sClient, error) {
	k8sOnce.Do(func() {
		kubeconfigFlag, _ := rootCmd.PersistentFlags().GetString("kubeconfig")
		contextFlag, _ := rootCmd.PersistentFlags().GetString("context")
		kubeconfigPath := resolveKubeconfigPath(kubeconfigFlag, appConfig)
		contextName := resolveContextName(contextFlag, appConfig)
		kubeConfig := newKubeConfig(kubeconfigPath, contextName)

		restCfg, err := kubeConfig.ClientConfig()
		if err != nil {
			k8sErr = fmt.Errorf(
				"kubeconfig: %w\n\nMake sure you have a valid kubeconfig "+
					"(--kubeconfig, --context, $KUBECONFIG, ~/.kubectl-pvc.yaml, or ~/.kube/config) "+
					"and a running cluster",
				err,
			)
			return
		}

		c, err := client.NewK8s(restCfg)
		if err != nil {
			k8sErr = err
			return
		}
		retries, err := appConfig.ParseRetries()
		if err != nil {
			k8sErr = fmt.Errorf("config: %w", err)
			return
		}
		if rootCmd.PersistentFlags().Changed("retries") {
			flagRetries, _ := rootCmd.PersistentFlags().GetInt("retries")
			if flagRetries < 1 {
				k8sErr = fmt.Errorf("--retries must be positive, got %d", flagRetries)
				return
			}
			retries = flagRetries
		}
		c.SetRetries(retries)
		k8sClient = c
	})
	return k8sClient, k8sErr
}

func buildVersion() string {
	if commit == "none" && date == "unknown" {
		return version
	}
	return fmt.Sprintf("%s (commit %s, built %s)", version, commit, date)
}

var rootCmd = &cobra.Command{
	Use:     "kubectl-pvc",
	Version: buildVersion(),
	Short:   "A kubectl plugin to browse and manage PVC contents",
	Long:    `A kubectl plugin that provides CLI access to PersistentVolumeClaim contents via the PVC Explorer operator.`,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		configPath, _ := cmd.Flags().GetString("config")
		cfg, err := config.Load(configPath)
		if err != nil {
			return fmt.Errorf("load config: %w", err)
		}
		if _, err := cfg.ParseTimeout(); err != nil {
			return fmt.Errorf("config: %w", err)
		}
		if _, err := cfg.ParseRetries(); err != nil {
			return fmt.Errorf("config: %w", err)
		}
		appConfig = cfg
		cmd.SetContext(config.WithContext(cmd.Context(), cfg))

		timeout, _ := cmd.Flags().GetDuration("timeout")
		if timeout < 0 {
			return fmt.Errorf("--timeout must be non-negative, got %s", timeout)
		}
		retries, _ := cmd.Flags().GetInt("retries")
		if cmd.Flags().Changed("retries") && retries < 1 {
			return fmt.Errorf("--retries must be positive, got %d", retries)
		}
		verbose, _ := cmd.Flags().GetBool("verbose")
		debug, _ := cmd.Flags().GetBool("debug")
		logging.SetEnabled(resolveVerbose(cfg, verbose, debug))
		maybeNotifyUpdate(cmd)
		return nil
	},
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		if exitErr, ok := errors.AsType[*commands.ExitCodeError](err); ok {
			if exitErr.Error() != "" {
				_, _ = fmt.Fprintln(os.Stderr, exitErr)
			}
			os.Exit(exitErr.Code)
		}
		_, _ = fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func init() {
	rootCmd.PersistentFlags().StringP(
		"namespace", "n", "",
		"Kubernetes namespace (default: $PVC_EXPLORER_NAMESPACE, config, or 'default')",
	)
	rootCmd.PersistentFlags().String(
		"config", "",
		"Path to config file (default: $PVC_EXPLORER_CONFIG or ~/.kubectl-pvc.yaml)",
	)
	rootCmd.PersistentFlags().String(
		"kubeconfig", "",
		"Path to kubeconfig file (default: config, $KUBECONFIG, or ~/.kube/config)",
	)
	rootCmd.PersistentFlags().String("context", "", "Kubeconfig context to use (default: current-context)")
	rootCmd.PersistentFlags().Duration(
		"timeout", 0,
		"Timeout for Kubernetes API and agent requests (e.g. 30s; 0 = no timeout)",
	)
	rootCmd.PersistentFlags().Int(
		"retries", 0,
		"Maximum attempts for transient API failures (default 3; 0 = config/default)",
	)
	rootCmd.PersistentFlags().Bool("verbose", false, "Enable debug logging")
	rootCmd.PersistentFlags().Bool("debug", false, "Enable debug logging (alias for --verbose)")
	rootCmd.PersistentFlags().Bool("no-update-check", false, "Disable checking for newer plugin releases")

	rootCmd.AddCommand(commands.NewListCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewScopeCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewCreateCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewWakeCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewSleepCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewLsCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewCatCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewCpCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewExecCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewMountCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewInfoCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewLogsCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewRestartCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewEventsCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewDeleteCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewHeadCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewTailCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewRmCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewMvCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewSpaceCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewMkdirCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewChmodCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewChownCmd(getK8sClient))
	rootCmd.AddCommand(commands.NewWatchCmd(getK8sClient))
}
