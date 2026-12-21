package cli

import (
	"sort"
	"strconv"
	"strings"

	"github.com/3ux1n3/ynab-cli/internal/money"
	"github.com/3ux1n3/ynab-cli/internal/ynab"
	"github.com/spf13/cobra"
)

// dec is the exact decimal used in JSON output.
func (s *session) dec(m int64) string { return money.Decimal(m, s.fmt.DecimalDigits) }

func (s *session) decPtr(m *int64) *string {
	if m == nil {
		return nil
	}
	d := s.dec(*m)
	return &d
}

// envelope puts the plan and currency next to every JSON result, so amounts
// are never read in the wrong currency.
func (s *session) envelope(fields map[string]any) map[string]any {
	fields["plan"] = s.plan.Name
	fields["plan_id"] = s.plan.ID
	fields["currency"] = s.fmt.ISOCode
	return fields
}

func (a *app) accountsCmd() *cobra.Command {
	var all bool
	cmd := &cobra.Command{
		Use: "accounts", Short: "List accounts and balances", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := a.open(cmd.Context())
			if err != nil {
				return err
			}
			accounts, err := s.Accounts(cmd.Context(), s.plan.ID)
			if err != nil {
				return err
			}
			type view struct {
				ID        string `json:"id"`
				Name      string `json:"name"`
				Type      string `json:"type"`
				OnBudget  bool   `json:"on_budget"`
				Closed    bool   `json:"closed"`
				Balance   string `json:"balance"`
				Cleared   string `json:"cleared_balance"`
				Uncleared string `json:"uncleared_balance"`
			}
			views := []view{}
			var total int64
			t := table{head: []string{"Name", "Type", "On budget", ">Cleared", ">Uncleared", ">Balance", "ID"}}
			for _, x := range accounts {
				if x.Deleted || (x.Closed && !all) {
					continue
				}
				total += x.Balance
				views = append(views, view{x.ID, x.Name, x.Type, x.OnBudget, x.Closed, s.dec(x.Balance), s.dec(x.ClearedBalance), s.dec(x.UnclearedBalance)})
				name := x.Name
				if x.Closed {
					name += " (closed)"
				}
				t.add(name, x.Type, yesNo(x.OnBudget), s.fmt.String(x.ClearedBalance), s.fmt.String(x.UnclearedBalance), s.fmt.String(x.Balance), x.ID)
			}
			if a.jsonOut {
				return a.printJSON(s.envelope(map[string]any{"accounts": views, "total_balance": s.dec(total)}))
			}
			t.total = []string{"Total", "", "", "", "", s.fmt.String(total), ""}
			t.print(a.out)
			return nil
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "include closed accounts")
	return cmd
}

type categoryView struct {
	ID          string  `json:"id"`
	Group       string  `json:"group"`
	Name        string  `json:"name"`
	Hidden      bool    `json:"hidden"`
	Assigned    string  `json:"assigned"`
	Activity    string  `json:"activity"`
	Available   string  `json:"available"`
	TargetType  *string `json:"target_type"`
	Target      *string `json:"target"`
	Underfunded *string `json:"underfunded"`
}

func (s *session) categoryView(c ynab.Category) categoryView {
	return categoryView{c.ID, c.GroupName, c.Name, c.Hidden, s.dec(c.Budgeted), s.dec(c.Activity), s.dec(c.Balance),
		c.GoalType, s.decPtr(c.GoalTarget), s.decPtr(c.GoalUnderFunded)}
}

func (a *app) categoriesCmd() *cobra.Command {
	var month string
	var all bool
	cmd := &cobra.Command{
		Use: "categories", Short: "List categories for a month, or assign money to one", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			m, err := a.parseMonth(month)
			if err != nil {
				return err
			}
			s, err := a.open(cmd.Context())
			if err != nil {
				return err
			}
			detail, err := s.Month(cmd.Context(), s.plan.ID, m)
			if err != nil {
				return err
			}
			sort.SliceStable(detail.Categories, func(i, j int) bool {
				x, y := detail.Categories[i], detail.Categories[j]
				if x.GroupName != y.GroupName {
					return plain(x.GroupName) < plain(y.GroupName)
				}
				return plain(x.Name) < plain(y.Name)
			})
			views := []categoryView{}
			t := table{head: []string{"Group", "Category", ">Assigned", ">Activity", ">Available", "ID"}}
			for _, c := range detail.Categories {
				if c.Deleted || c.Internal || (c.Hidden && !all) {
					continue
				}
				views = append(views, s.categoryView(c))
				t.add(c.GroupName, c.Name, s.fmt.String(c.Budgeted), s.fmt.String(c.Activity), s.fmt.String(c.Balance), c.ID)
			}
			if a.jsonOut {
				return a.printJSON(s.envelope(map[string]any{"month": m[:7], "categories": views, "ready_to_assign": s.dec(detail.ToBeBudgeted)}))
			}
			t.print(a.out)
			cmd.Printf("\nReady to Assign: %s\n", s.fmt.String(detail.ToBeBudgeted))
			return nil
		},
	}
	cmd.Flags().StringVar(&month, "month", "current", "month as YYYY-MM")
	cmd.Flags().BoolVar(&all, "all", false, "include hidden categories")
	cmd.AddCommand(a.assignCmd())
	return cmd
}

func (a *app) monthsCmd() *cobra.Command {
	var limit int
	cmd := &cobra.Command{
		Use: "months", Short: "Compare income, assigned and activity by month", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := a.open(cmd.Context())
			if err != nil {
				return err
			}
			months, err := s.Months(cmd.Context(), s.plan.ID)
			if err != nil {
				return err
			}
			sort.Slice(months, func(i, j int) bool { return months[i].Month > months[j].Month })
			type view struct {
				Month         string `json:"month"`
				Income        string `json:"income"`
				Assigned      string `json:"assigned"`
				Activity      string `json:"activity"`
				ReadyToAssign string `json:"ready_to_assign"`
				AgeOfMoney    *int   `json:"age_of_money"`
			}
			views := []view{}
			t := table{head: []string{"Month", ">Income", ">Assigned", ">Activity", ">Ready to Assign", ">Age of money"}}
			for _, m := range months {
				if m.Deleted || len(m.Month) < 7 {
					continue
				}
				if limit > 0 && len(views) == limit {
					break
				}
				views = append(views, view{m.Month[:7], s.dec(m.Income), s.dec(m.Budgeted), s.dec(m.Activity), s.dec(m.ToBeBudgeted), m.AgeOfMoney})
				age := ""
				if m.AgeOfMoney != nil {
					age = strconv.Itoa(*m.AgeOfMoney) + " days"
				}
				t.add(m.Month[:7], s.fmt.String(m.Income), s.fmt.String(m.Budgeted), s.fmt.String(m.Activity), s.fmt.String(m.ToBeBudgeted), age)
			}
			if a.jsonOut {
				return a.printJSON(s.envelope(map[string]any{"months": views}))
			}
			t.print(a.out)
			return nil
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 12, "how many months to show, newest first (0 for all)")
	return cmd
}

func (a *app) payeesCmd() *cobra.Command {
	var search string
	cmd := &cobra.Command{
		Use: "payees", Short: "List payees", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := a.open(cmd.Context())
			if err != nil {
				return err
			}
			payees, err := s.Payees(cmd.Context(), s.plan.ID)
			if err != nil {
				return err
			}
			type view struct {
				ID       string `json:"id"`
				Name     string `json:"name"`
				Transfer bool   `json:"transfer"`
			}
			views := []view{}
			t := table{head: []string{"Name", "ID"}}
			sort.Slice(payees, func(i, j int) bool { return strings.ToLower(payees[i].Name) < strings.ToLower(payees[j].Name) })
			for _, p := range payees {
				if p.Deleted || !contains(p.Name, search) {
					continue
				}
				views = append(views, view{p.ID, p.Name, p.TransferAccountID != nil})
				t.add(p.Name, p.ID)
			}
			if a.jsonOut {
				return a.printJSON(s.envelope(map[string]any{"payees": views}))
			}
			t.print(a.out)
			return nil
		},
	}
	cmd.Flags().StringVar(&search, "search", "", "only names containing this text")
	return cmd
}

func contains(s, part string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(part))
}
