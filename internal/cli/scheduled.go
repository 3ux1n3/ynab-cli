package cli

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/3ux1n3/ynab-cli/internal/ynab"
	"github.com/spf13/cobra"
)

var frequencies = []string{"never", "daily", "weekly", "everyOtherWeek", "twiceAMonth", "every4Weeks", "monthly",
	"everyOtherMonth", "every3Months", "every4Months", "twiceAYear", "yearly", "everyOtherYear"}

func (s *session) scheduledFields(x ynab.Scheduled) []field {
	return []field{
		{"ID", x.ID}, {"Next date", x.DateNext}, {"Repeats", x.Frequency}, {"Account", x.AccountName}, {"Payee", deref(x.PayeeName)},
		{"Category", categoryLabel(x.CategoryID, x.CategoryName, x.TransferAccountID)}, {"Amount", s.dec(x.Amount)}, {"Memo", deref(x.Memo)}, {"Flag", deref(x.FlagColor)},
	}
}

func (a *app) scheduledCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "scheduled", Short: "List, add, change and delete scheduled transactions"}
	cmd.AddCommand(a.scheduledListCmd(), a.scheduledAddCmd(), a.scheduledUpdateCmd(), a.scheduledDeleteCmd())
	return cmd
}

func (a *app) scheduledListCmd() *cobra.Command {
	return &cobra.Command{
		Use: "list", Short: "List scheduled transactions, soonest first", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			s, err := a.open(cmd.Context())
			if err != nil {
				return err
			}
			items, err := s.ScheduledList(cmd.Context(), s.plan.ID)
			if err != nil {
				return err
			}
			items = slices.DeleteFunc(items, func(x ynab.Scheduled) bool { return x.Deleted })
			sort.SliceStable(items, func(i, j int) bool { return items[i].DateNext < items[j].DateNext })
			type view struct {
				ID        string      `json:"id"`
				NextDate  string      `json:"next_date"`
				Frequency string      `json:"frequency"`
				Account   string      `json:"account"`
				Payee     string      `json:"payee"`
				Category  string      `json:"category"`
				Amount    string      `json:"amount"`
				Memo      string      `json:"memo"`
				Flag      string      `json:"flag"`
				Transfer  bool        `json:"transfer"`
				Splits    []splitView `json:"splits,omitempty"`
			}
			views := []view{}
			t := table{head: []string{"Next date", "Repeats", "Account", "Payee", "Category", ">Amount", "Memo", "ID"}}
			for _, x := range items {
				v := view{x.ID, x.DateNext, x.Frequency, x.AccountName, deref(x.PayeeName), categoryLabel(x.CategoryID, x.CategoryName, x.TransferAccountID), s.dec(x.Amount), deref(x.Memo), deref(x.FlagColor), x.TransferAccountID != nil, nil}
				for _, p := range liveSplits(x.Subtransactions) {
					v.Splits = append(v.Splits, splitView{s.dec(p.Amount), deref(p.PayeeName), deref(p.CategoryName), deref(p.Memo), p.TransferAccountID != nil})
				}
				views = append(views, v)
				t.add(x.DateNext, x.Frequency, x.AccountName, v.Payee, v.Category, s.fmt.String(x.Amount), v.Memo, x.ID)
			}
			if a.jsonOut {
				return a.printJSON(s.envelope(map[string]any{"scheduled": views}))
			}
			t.print(a.out)
			return nil
		},
	}
}

func (a *app) checkFuture(date string) error {
	if _, err := parseDate(date); err != nil {
		return err
	}
	if date <= a.today() {
		return errors.New("a scheduled transaction needs a future date")
	}
	if date > a.now().AddDate(5, 0, 0).Format("2006-01-02") {
		return errors.New("YNAB allows scheduled dates up to 5 years ahead")
	}
	return nil
}

func checkFrequency(f string) (string, error) {
	for _, known := range frequencies {
		if strings.EqualFold(f, known) {
			return known, nil
		}
	}
	return "", fmt.Errorf("unknown frequency %q; use one of: %s", f, strings.Join(frequencies, ", "))
}

// scheduledBody sends every field, because YNAB replaces the whole item.
func scheduledBody(x ynab.Scheduled, fields map[string]any) map[string]any {
	body := map[string]any{
		"account_id": x.AccountID, "date": x.DateNext, "amount": x.Amount, "payee_id": x.PayeeID,
		"category_id": x.CategoryID, "memo": x.Memo, "flag_color": x.FlagColor, "frequency": x.Frequency,
	}
	if name, ok := fields["payee_name"]; ok {
		body["payee_name"] = name
	}
	return body
}

func applyScheduled(x ynab.Scheduled, d draft) ynab.Scheduled {
	x.AccountID, x.AccountName, x.Amount, x.PayeeID, x.PayeeName = d.accountID, d.accountName, d.amount, d.payeeID, d.payeeName
	x.CategoryID, x.CategoryName, x.Memo, x.FlagColor = d.categoryID, d.categoryName, d.memo, d.flag
	return x
}

func (a *app) scheduledAddCmd() *cobra.Command {
	var e entry
	var yes bool
	var frequency string
	cmd := &cobra.Command{
		Use: "add", Short: "Add a scheduled transaction", Args: cobra.NoArgs,
		Example: `  ynab-cli scheduled add --account Checking --outflow 15 --payee Netflix --category Subscriptions --date 2027-01-05 --repeats monthly`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := a.checkFuture(e.date); err != nil {
				return err
			}
			freq, err := checkFrequency(frequency)
			if err != nil {
				return err
			}
			s, err := a.openForEdit(cmd)
			if err != nil {
				return err
			}
			d := draft{}
			fields, err := e.resolve(cmd, s, &d)
			if err != nil {
				return err
			}
			x := applyScheduled(ynab.Scheduled{DateNext: e.date, Frequency: freq}, d)
			return a.run(s, change{
				action: "Add scheduled transaction", after: s.scheduledFields(x),
				apply: func() ([]field, error) {
					saved, err := s.CreateScheduled(cmd.Context(), s.plan.ID, scheduledBody(x, fields))
					return s.scheduledFields(saved), err
				},
			}, yes)
		},
	}
	e.flags(cmd, true)
	cmd.MarkFlagRequired("date")
	cmd.Flags().StringVar(&frequency, "repeats", "never", "how often: "+strings.Join(frequencies, ", "))
	addYes(cmd, &yes)
	return cmd
}

func (a *app) scheduledUpdateCmd() *cobra.Command {
	var e entry
	var yes bool
	var frequency string
	cmd := &cobra.Command{
		Use: "update <id>", Short: "Change a scheduled transaction", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			set := cmd.Flags().Changed
			s, err := a.openForEdit(cmd)
			if err != nil {
				return err
			}
			old, err := s.Scheduled(cmd.Context(), s.plan.ID, args[0])
			if err != nil {
				return err
			}
			if len(liveSplits(old.Subtransactions)) > 0 {
				return errors.New("split scheduled transactions cannot be changed through YNAB's API; edit it in YNAB")
			}
			d := draft{old.AccountID, old.AccountName, old.Amount, old.PayeeID, old.PayeeName, old.CategoryID, old.CategoryName,
				old.Memo, old.FlagColor, old.TransferAccountID != nil, false}
			fields, err := e.resolve(cmd, s, &d)
			if err != nil {
				return err
			}
			next := applyScheduled(old, d)
			if set("date") {
				if err := a.checkFuture(e.date); err != nil {
					return err
				}
				next.DateNext = e.date
			}
			if set("repeats") {
				if next.Frequency, err = checkFrequency(frequency); err != nil {
					return err
				}
			}
			if len(fields) == 0 && !set("date") && !set("repeats") {
				return errors.New("nothing to change; add at least one option such as --outflow")
			}
			return a.run(s, change{
				action: "Update scheduled transaction", before: s.scheduledFields(old), after: s.scheduledFields(next),
				apply: func() ([]field, error) {
					saved, err := s.UpdateScheduled(cmd.Context(), s.plan.ID, old.ID, scheduledBody(next, fields))
					return s.scheduledFields(saved), err
				},
			}, yes)
		},
	}
	e.flags(cmd, false)
	cmd.Flags().StringVar(&frequency, "repeats", "", "how often: "+strings.Join(frequencies, ", "))
	addYes(cmd, &yes)
	return cmd
}

func (a *app) scheduledDeleteCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use: "delete <id>", Short: "Delete a scheduled transaction and its future repeats", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := a.openForEdit(cmd)
			if err != nil {
				return err
			}
			old, err := s.Scheduled(cmd.Context(), s.plan.ID, args[0])
			if err != nil {
				return err
			}
			return a.run(s, change{
				action: "Delete scheduled transaction", before: s.scheduledFields(old),
				apply: func() ([]field, error) {
					_, err := s.DeleteScheduled(cmd.Context(), s.plan.ID, old.ID)
					return nil, err
				},
			}, yes)
		},
	}
	addYes(cmd, &yes)
	return cmd
}
