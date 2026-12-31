package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/GetStream/Vision-Agents/acceleration/internal/config"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
)

// runAccounts validates provider-accounts.yaml overlays and prints redacted account readiness.
// It never prints any secret value.
func runAccounts(args []string, settings config.Config, out io.Writer) error {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		_, _ = fmt.Fprintln(out, "usage: router accounts check [--file <provider-accounts.yaml>] [--routing <router.yaml>] [--json]")
		return nil
	}
	switch args[0] {
	case "check":
		return runAccountsCheck(args[1:], settings, out)
	default:
		return fmt.Errorf("accounts: unknown subcommand %q (expected check)", args[0])
	}
}

func runAccountsCheck(args []string, settings config.Config, out io.Writer) error {
	fs := flag.NewFlagSet("accounts check", flag.ContinueOnError)
	fs.SetOutput(out)
	filePath := fs.String("file", settings.ProviderAccounts.File, "path to provider-accounts.yaml")
	routingPath := fs.String("routing", settings.RoutingConfig, "path to router.yaml")
	asJSON := fs.Bool("json", false, "output redacted report as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}

	inlineYAML := settings.ProviderAccounts.YAML
	if *filePath != "" && *filePath != settings.ProviderAccounts.File {
		inlineYAML = ""
	}
	accounts, err := routing.LoadProviderAccounts(*filePath, inlineYAML)
	if err != nil {
		return err
	}
	if accounts == nil {
		return errors.New("accounts check: no provider accounts configured (pass --file or set ROUTER_PROVIDER_ACCOUNTS_FILE / ROUTER_PROVIDER_ACCOUNTS_YAML)")
	}
	cfg, _, err := routing.LoadConfigWithAccounts(*routingPath, accounts)
	if err != nil {
		return err
	}

	report := routing.CheckAccounts(cfg, accounts, time.Now().UTC())
	if *asJSON {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			return err
		}
	} else {
		_, _ = fmt.Fprintf(out, "provider-accounts revision: %s\n", report.Revision)
		tw := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "ACCOUNT\tPROVIDER\tAUTH\tSOURCE_ENV\tKEYS\tLEGACY_ALIAS\tREADY\tISSUE")
		for _, acct := range report.Accounts {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\t%t\t%t\t%s\n",
				acct.AccountID, acct.Provider, acct.AuthType, acct.SourceEnv, acct.KeyCount, acct.UsedLegacyAlias, acct.Ready, acct.Issue)
		}
		_ = tw.Flush()
	}

	if !report.OK() {
		return fmt.Errorf("accounts check failed with %d issue(s)", len(report.Issues))
	}
	return nil
}
