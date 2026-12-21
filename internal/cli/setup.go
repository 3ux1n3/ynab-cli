package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/3ux1n3/ynab-cli/internal/config"
	"github.com/3ux1n3/ynab-cli/internal/ynab"
	"github.com/spf13/cobra"
	"github.com/zalando/go-keyring"
	"golang.org/x/term"
)

func (a *app) authCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "auth", Short: "Sign in and out"}

	login := &cobra.Command{
		Use:   "login",
		Short: "Check a personal access token and save it in the system keychain",
		Long: `Create a personal access token in YNAB on the web, under
Account Settings > Developer Settings, then paste it here. It is not shown as
you type. To read it from another program, pipe it in.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			token, err := a.readToken()
			if err != nil {
				return err
			}
			plans, err := ynab.New(token, a.baseURL, version(), true).Plans(cmd.Context())
			if err != nil {
				return err
			}
			if err := keyring.Set(keychainService, keychainAccount, token); err != nil {
				return fmt.Errorf("could not save to the system keychain (you can set %s instead): %w", envToken, err)
			}
			fmt.Fprintf(a.out, "Signed in. Plans available: %d.\n", len(plans))
			return nil
		},
	}
	status := &cobra.Command{
		Use: "status", Short: "Show whether you are signed in", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, cfg, err := a.client()
			if err != nil {
				return err
			}
			if _, err := c.Plans(cmd.Context()); err != nil {
				return err
			}
			_, source, _ := a.token()
			if a.jsonOut {
				return a.printJSON(map[string]any{
					"signed_in": true, "token_source": source, "read_only": a.readOnly(cfg),
					"default_plan": cfg.DefaultPlanName, "default_plan_id": cfg.DefaultPlanID,
				})
			}
			plan := cfg.DefaultPlanName
			if plan == "" {
				plan = "not set"
			}
			fmt.Fprintf(a.out, "Signed in (token from %s)\nDefault plan: %s\nRead-only: %s\n", source, clean(plan), yesNo(a.readOnly(cfg)))
			return nil
		},
	}
	logout := &cobra.Command{
		Use: "logout", Short: "Remove the token from the system keychain", Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			err := keyring.Delete(keychainService, keychainAccount)
			if err != nil && !errors.Is(err, keyring.ErrNotFound) {
				return err
			}
			fmt.Fprintln(a.out, "Signed out on this computer. To cancel the token itself, revoke it in YNAB's Developer Settings.")
			return nil
		},
	}
	cmd.AddCommand(login, status, logout)
	return cmd
}

func (a *app) readToken() (string, error) {
	var b []byte
	var err error
	if f, ok := a.in.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		fmt.Fprint(a.err, "Personal access token: ")
		b, err = term.ReadPassword(int(f.Fd()))
		fmt.Fprintln(a.err)
	} else {
		b, err = io.ReadAll(io.LimitReader(a.in, 4096))
	}
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(b))
	if token == "" || strings.ContainsAny(token, " \t\r\n") {
		return "", errors.New("that does not look like an access token")
	}
	return token, nil
}

func (a *app) plansCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use: "plans", Short: "List plans, or choose the default one", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, cfg, err := a.client()
			if err != nil {
				return err
			}
			plans, err := c.Plans(cmd.Context())
			if err != nil {
				return err
			}
			type view struct {
				ID           string `json:"id"`
				Name         string `json:"name"`
				Currency     string `json:"currency"`
				FirstMonth   string `json:"first_month"`
				LastMonth    string `json:"last_month"`
				LastModified string `json:"last_modified"`
				Default      bool   `json:"default"`
			}
			views := []view{}
			t := table{head: []string{"Name", "Currency", "First month", "Last month", "Default", "ID"}}
			for _, p := range plans {
				v := view{ID: p.ID, Name: p.Name, FirstMonth: p.FirstMonth, LastMonth: p.LastMonth, LastModified: p.LastModifiedOn, Default: p.ID == cfg.DefaultPlanID}
				if p.CurrencyFormat != nil {
					v.Currency = p.CurrencyFormat.ISOCode
				}
				views = append(views, v)
				mark := ""
				if v.Default {
					mark = "yes"
				}
				t.add(v.Name, v.Currency, v.FirstMonth, v.LastMonth, mark, v.ID)
			}
			if a.jsonOut {
				return a.printJSON(map[string]any{"plans": views})
			}
			t.print(a.out)
			return nil
		},
	}
	cmd.AddCommand(&cobra.Command{
		Use: "use <name or id>", Short: "Set the default plan", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			c, cfg, err := a.client()
			if err != nil {
				return err
			}
			plans, err := c.Plans(cmd.Context())
			if err != nil {
				return err
			}
			p, err := findPlan(plans, args[0])
			if err != nil {
				return err
			}
			cfg.DefaultPlanID, cfg.DefaultPlanName = p.ID, p.Name
			if err := config.Save(a.configPath, cfg); err != nil {
				return err
			}
			fmt.Fprintf(a.out, "Default plan: %s\n", clean(p.Name))
			return nil
		},
	})
	return cmd
}

func (a *app) readOnlyCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "read-only [on|off]",
		Short: "Show or change the setting that refuses every edit",
		Long: `Show or change the setting that refuses every edit.

This is a guardrail in ynab-cli. The access token itself can still edit your
plans if another program uses it.`,
		Args: cobra.MaximumNArgs(1), ValidArgs: []string{"on", "off"},
		RunE: func(_ *cobra.Command, args []string) error {
			cfg, err := config.Load(a.configPath)
			if err != nil {
				return err
			}
			if len(args) == 1 {
				if args[0] != "on" && args[0] != "off" {
					return fmt.Errorf("use on or off, not %q", args[0])
				}
				cfg.ReadOnly = args[0] == "on"
				if err := config.Save(a.configPath, cfg); err != nil {
					return err
				}
			}
			on := a.readOnly(cfg)
			if a.jsonOut {
				return a.printJSON(map[string]any{"read_only": on})
			}
			fmt.Fprintf(a.out, "Read-only: %s\n", yesNo(on))
			if on && !cfg.ReadOnly {
				fmt.Fprintf(a.out, "Turned on by --read-only or %s.\n", envReadOnly)
			}
			return nil
		},
	}
}
