package cli

import (
	"fmt"
	"sort"

	"github.com/3ux1n3/ynab-cli/internal/ynab"
	"github.com/spf13/cobra"
)

type spendingRow struct {
	name   string
	amount int64 // positive means money spent
	count  int
}

// spending totals money spent from budget accounts. Refunds reduce it. Income
// and transfers between budget accounts are left out; a transfer to a tracking
// account counts when it has a category, as it does in YNAB.
func spending(txs []ynab.Transaction, accounts []ynab.Account, groups []ynab.CategoryGroup, by string) []spendingRow {
	tracking := map[string]bool{}
	for _, x := range accounts {
		tracking[x.ID] = !x.OnBudget
	}
	group, income := map[string]string{}, map[string]bool{}
	for _, c := range flatten(groups) {
		group[c.ID] = c.GroupName
		// Uncategorized is internal too, but it holds real spending.
		income[c.ID] = c.Internal && c.Name != uncategorizedName
	}
	rows := map[string]*spendingRow{}
	count := func(t ynab.Transaction, amount int64, categoryID, categoryName, payee, transfer *string) {
		if (transfer != nil && categoryID == nil) || income[deref(categoryID)] {
			return
		}
		category, groupName := deref(categoryName), group[deref(categoryID)]
		if categoryID == nil || category == "" {
			category = uncategorizedName
		}
		if groupName == "" || category == uncategorizedName {
			groupName = uncategorizedName
		}
		key := ""
		switch by {
		case "category":
			key = category
			if groupName != category {
				key = groupName + "/" + category
			}
		case "group":
			key = groupName
		case "payee":
			if key = deref(payee); key == "" {
				key = "(no payee)"
			}
		case "month":
			key = t.Date[:min(7, len(t.Date))]
		}
		if rows[key] == nil {
			rows[key] = &spendingRow{name: key}
		}
		rows[key].amount -= amount
		rows[key].count++
	}
	for _, t := range txs {
		if t.Deleted || tracking[t.AccountID] {
			continue
		}
		splits := liveSplits(t.Subtransactions)
		if len(splits) == 0 {
			count(t, t.Amount, t.CategoryID, t.CategoryName, t.PayeeName, t.TransferAccountID)
			continue
		}
		for _, p := range splits {
			payee := p.PayeeName
			if deref(payee) == "" {
				payee = t.PayeeName
			}
			count(t, p.Amount, p.CategoryID, p.CategoryName, payee, p.TransferAccountID)
		}
	}
	out := []spendingRow{}
	for _, r := range rows {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		if by != "month" && out[i].amount != out[j].amount {
			return out[i].amount > out[j].amount
		}
		return out[i].name < out[j].name
	})
	return out
}

func (a *app) reportCmd() *cobra.Command {
	var by, since, until string
	cmd := &cobra.Command{
		Use:   "spending",
		Short: "Total spending by category, group, payee or month (this month by default)",
		Long: `Total what you spent from budget accounts.

Refunds reduce spending. Income and transfers between budget accounts are left
out. A transfer to a tracking account counts when it has a category.`,
		Example: `  ynab-cli report spending
  ynab-cli report spending --by month --since 2026-07-01`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			switch by {
			case "category", "group", "payee", "month":
			default:
				return fmt.Errorf("cannot group by %q; use category, group, payee or month", by)
			}
			if since == "" {
				since = a.today()[:8] + "01"
			}
			if until == "" {
				until = a.today()
			}
			if err := checkRange(since, until); err != nil {
				return err
			}
			s, err := a.open(ctx)
			if err != nil {
				return err
			}
			accounts, err := s.Accounts(ctx, s.plan.ID)
			if err != nil {
				return err
			}
			groups, err := s.Categories(ctx, s.plan.ID)
			if err != nil {
				return err
			}
			txs, err := s.Transactions(ctx, s.plan.ID, since, until, "")
			if err != nil {
				return err
			}
			type view struct {
				Name  string `json:"name"`
				Spent string `json:"spent"`
				Count int    `json:"transactions"`
			}
			views := []view{}
			var total int64
			var count int
			t := table{head: []string{by, ">Spent", ">Transactions"}}
			for _, r := range spending(txs, accounts, groups, by) {
				total += r.amount
				count += r.count
				views = append(views, view{r.name, s.dec(r.amount), r.count})
				t.add(r.name, s.fmt.String(r.amount), fmt.Sprint(r.count))
			}
			if a.jsonOut {
				return a.printJSON(s.envelope(map[string]any{"by": by, "since": since, "until": until, "spending": views, "total": s.dec(total)}))
			}
			fmt.Fprintf(a.out, "Spending from %s to %s\n\n", since, until)
			t.total = []string{"Total", s.fmt.String(total), fmt.Sprint(count)}
			t.print(a.out)
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&by, "by", "category", "category, group, payee or month")
	f.StringVar(&since, "since", "", "first date, YYYY-MM-DD (default: start of this month)")
	f.StringVar(&until, "until", "", "last date, YYYY-MM-DD (default: today)")
	report := &cobra.Command{Use: "report", Short: "Summarize your plan"}
	report.AddCommand(cmd)
	return report
}
