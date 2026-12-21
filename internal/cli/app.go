// Package cli implements the ynab-cli commands.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime/debug"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/3ux1n3/ynab-cli/internal/config"
	"github.com/3ux1n3/ynab-cli/internal/money"
	"github.com/3ux1n3/ynab-cli/internal/ynab"
	"github.com/spf13/cobra"
	"github.com/zalando/go-keyring"
)

const (
	keychainService = "ynab-cli"
	keychainAccount = "default"

	envToken    = "YNAB_CLI_TOKEN"
	envPlan     = "YNAB_CLI_PLAN"
	envReadOnly = "YNAB_CLI_READ_ONLY"
)

type app struct {
	in         io.Reader
	out, err   io.Writer
	now        func() time.Time
	getenv     func(string) string
	configPath string
	baseURL    string

	planFlag     string
	jsonOut      bool
	readOnlyFlag bool
}

// Main runs the CLI and returns its exit code.
func Main(ctx context.Context, args []string) int {
	path, err := config.DefaultPath()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		return 1
	}
	a := &app{in: os.Stdin, out: os.Stdout, err: os.Stderr, now: time.Now, getenv: os.Getenv, configPath: path, baseURL: ynab.BaseURL}
	root := a.root()
	root.SetArgs(args)
	if err := root.ExecuteContext(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", clean(err.Error()))
		return 1
	}
	return 0
}

func version() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

func (a *app) root() *cobra.Command {
	root := &cobra.Command{
		Use:   "ynab-cli",
		Short: "Unofficial command-line interface for YNAB",
		Long: `Read and edit your YNAB plans from the terminal.

Edits are previews until you add --yes. This is an unofficial tool, not
affiliated with YNAB.

Environment:
  YNAB_CLI_TOKEN      access token to use instead of the one in the keychain
  YNAB_CLI_PLAN       plan name or id to use instead of the default plan
  YNAB_CLI_READ_ONLY  set to 1 to refuse every edit`,
		Version:       version(),
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	root.SetIn(a.in)
	root.SetOut(a.out)
	root.SetErr(a.err)
	f := root.PersistentFlags()
	f.StringVar(&a.planFlag, "plan", "", "plan name or id")
	f.BoolVar(&a.jsonOut, "json", false, "print JSON")
	f.BoolVar(&a.readOnlyFlag, "read-only", false, "refuse every edit")
	root.AddCommand(a.authCmd(), a.plansCmd(), a.readOnlyCmd(), a.accountsCmd(), a.categoriesCmd(),
		a.monthsCmd(), a.payeesCmd(), a.transactionsCmd(), a.scheduledCmd(), a.reportCmd())
	return root
}

// readOnly reports whether edits are blocked. Any one source can turn the
// block on; none can override another to turn it off.
func (a *app) readOnly(c config.Config) bool {
	env := strings.ToLower(strings.TrimSpace(a.getenv(envReadOnly)))
	return c.ReadOnly || a.readOnlyFlag || (env != "" && env != "0" && env != "false")
}

func (a *app) token() (token, source string, err error) {
	if t := strings.TrimSpace(a.getenv(envToken)); t != "" {
		return t, envToken, nil
	}
	t, err := keyring.Get(keychainService, keychainAccount)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", "", errors.New("not signed in; run `ynab-cli auth login`")
	}
	if err != nil {
		return "", "", fmt.Errorf("could not read the system keychain (you can set %s instead): %w", envToken, err)
	}
	return t, "keychain", nil
}

func (a *app) client() (*ynab.Client, config.Config, error) {
	cfg, err := config.Load(a.configPath)
	if err != nil {
		return nil, cfg, err
	}
	token, _, err := a.token()
	if err != nil {
		return nil, cfg, err
	}
	return ynab.New(token, a.baseURL, version(), a.readOnly(cfg)), cfg, nil
}

// session is a client bound to one plan.
type session struct {
	*ynab.Client
	plan ynab.Plan
	fmt  money.Format
}

func (a *app) open(ctx context.Context) (*session, error) {
	c, cfg, err := a.client()
	if err != nil {
		return nil, err
	}
	plans, err := c.Plans(ctx)
	if err != nil {
		return nil, err
	}
	plan, err := a.choosePlan(plans, cfg)
	if err != nil {
		return nil, err
	}
	s := &session{Client: c, plan: plan, fmt: money.Default}
	if plan.CurrencyFormat != nil {
		s.fmt = *plan.CurrencyFormat
	}
	return s, nil
}

func (a *app) choosePlan(plans []ynab.Plan, cfg config.Config) (ynab.Plan, error) {
	for _, want := range []string{a.planFlag, a.getenv(envPlan), cfg.DefaultPlanID} {
		if want != "" {
			return findPlan(plans, want)
		}
	}
	if len(plans) == 1 {
		return plans[0], nil
	}
	return ynab.Plan{}, errors.New("choose a plan with --plan, or set a default with `ynab-cli plans use <name>`")
}

func findPlan(plans []ynab.Plan, want string) (ynab.Plan, error) {
	return find("plan", want, plans, func(p ynab.Plan) (string, []string) { return p.ID, []string{p.Name} })
}

// find matches an id, or a whole name ignoring case. It never guesses: a
// partial match only produces suggestions, and a tie is an error.
func find[T any](kind, want string, items []T, key func(T) (id string, names []string)) (T, error) {
	var zero T
	var matches []T
	var ids, near []string
	want = strings.TrimSpace(want)
	for _, it := range items {
		id, names := key(it)
		if id == want {
			return it, nil
		}
		if want == "" {
			continue
		}
		if slices.ContainsFunc(names, func(n string) bool { return strings.EqualFold(strings.TrimSpace(n), want) }) {
			matches = append(matches, it)
			ids = append(ids, fmt.Sprintf("%s (%s)", names[len(names)-1], id))
		} else if slices.ContainsFunc(names, func(n string) bool { return contains(n, want) }) {
			near = append(near, fmt.Sprintf("%q", names[0]))
		}
	}
	switch {
	case len(matches) == 1:
		return matches[0], nil
	case len(matches) > 1:
		return zero, fmt.Errorf("%q matches more than one %s; use an id: %s", want, kind, strings.Join(ids, ", "))
	case len(near) > 0:
		return zero, fmt.Errorf("no %s named %q; did you mean %s?", kind, want, strings.Join(near[:min(len(near), 5)], ", "))
	}
	return zero, fmt.Errorf("no %s named %q", kind, want)
}

func findAccount(accounts []ynab.Account, want string) (ynab.Account, error) {
	return find("account", want, accounts, func(x ynab.Account) (string, []string) { return x.ID, []string{x.Name, plain(x.Name)} })
}

// plain drops leading emoji and symbols, so Groceries finds "🛒 Groceries".
func plain(s string) string {
	return strings.TrimLeftFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// findCategory accepts an id, a name, or "Group/Name" when a name is reused.
func findCategory(groups []ynab.CategoryGroup, want string) (ynab.Category, error) {
	return find("category", want, flatten(groups), func(c ynab.Category) (string, []string) {
		return c.ID, []string{c.Name, plain(c.Name), plain(c.GroupName) + "/" + plain(c.Name), c.GroupName + "/" + c.Name}
	})
}

func flatten(groups []ynab.CategoryGroup) []ynab.Category {
	var all []ynab.Category
	for _, g := range groups {
		if g.Deleted {
			continue
		}
		for _, c := range g.Categories {
			if c.Deleted {
				continue
			}
			c.GroupName = g.Name
			c.Hidden = c.Hidden || g.Hidden
			// g.Internal is not inherited: YNAB also sets it on the groups
			// every new plan starts with, such as Needs and Bills.
			all = append(all, c)
		}
	}
	return all
}

func (a *app) today() string { return a.now().Format(time.DateOnly) }

func parseDate(s string) (string, error) {
	if _, err := time.Parse(time.DateOnly, s); err != nil {
		return "", fmt.Errorf("invalid date %q: use YYYY-MM-DD", s)
	}
	return s, nil
}

// parseMonth accepts YYYY-MM or "current" and returns the month's first day.
func (a *app) parseMonth(s string) (string, error) {
	if s == "" || s == "current" {
		return a.now().Format("2006-01") + "-01", nil
	}
	if _, err := time.Parse("2006-01", s); err != nil {
		return "", fmt.Errorf("invalid month %q: use YYYY-MM or current", s)
	}
	return s + "-01", nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
