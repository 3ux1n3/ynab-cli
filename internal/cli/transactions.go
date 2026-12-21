package cli

import (
	"errors"
	"fmt"
	"slices"
	"sort"

	"github.com/3ux1n3/ynab-cli/internal/money"
	"github.com/3ux1n3/ynab-cli/internal/ynab"
	"github.com/spf13/cobra"
)

func parseAmount(s *session, v string) (int64, error) { return money.Parse(v, s.fmt.DecimalDigits) }
func parseSigned(s *session, v string) (int64, error) {
	return money.ParseSigned(v, s.fmt.DecimalDigits)
}

type splitView struct {
	Amount   string `json:"amount"`
	Payee    string `json:"payee"`
	Category string `json:"category"`
	Memo     string `json:"memo"`
	Transfer bool   `json:"transfer"`
}

type transactionView struct {
	ID       string      `json:"id"`
	Date     string      `json:"date"`
	Account  string      `json:"account"`
	Payee    string      `json:"payee"`
	Category string      `json:"category"`
	Amount   string      `json:"amount"`
	Memo     string      `json:"memo"`
	Cleared  string      `json:"cleared"`
	Approved bool        `json:"approved"`
	Flag     string      `json:"flag"`
	Transfer bool        `json:"transfer"`
	Splits   []splitView `json:"splits,omitempty"`
}

func (s *session) transactionView(t ynab.Transaction) transactionView {
	v := transactionView{t.ID, t.Date, t.AccountName, deref(t.PayeeName), categoryLabel(t.CategoryID, t.CategoryName, t.TransferAccountID), s.dec(t.Amount),
		deref(t.Memo), t.Cleared, t.Approved, deref(t.FlagColor), t.TransferAccountID != nil, nil}
	for _, p := range liveSplits(t.Subtransactions) {
		v.Splits = append(v.Splits, splitView{s.dec(p.Amount), deref(p.PayeeName), deref(p.CategoryName), deref(p.Memo), p.TransferAccountID != nil})
	}
	return v
}

func liveSplits(subs []ynab.Subtransaction) []ynab.Subtransaction {
	var live []ynab.Subtransaction
	for _, p := range subs {
		if !p.Deleted {
			live = append(live, p)
		}
	}
	return live
}

func (s *session) transactionFields(t ynab.Transaction) []field {
	return []field{
		{"ID", t.ID}, {"Date", t.Date}, {"Account", t.AccountName}, {"Payee", deref(t.PayeeName)}, {"Category", categoryLabel(t.CategoryID, t.CategoryName, t.TransferAccountID)},
		{"Amount", s.dec(t.Amount)}, {"Memo", deref(t.Memo)}, {"Cleared", t.Cleared}, {"Approved", yesNo(t.Approved)}, {"Flag", deref(t.FlagColor)},
	}
}

func (a *app) transactionsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use: "transactions", Aliases: []string{"tx"}, Short: "List, add, change and delete transactions",
	}
	cmd.AddCommand(a.txListCmd(), a.txShowCmd(), a.txAddCmd(), a.txUpdateCmd(), a.txDeleteCmd())
	return cmd
}

func (a *app) txListCmd() *cobra.Command {
	var since, until, account, category, payee, search string
	var uncategorized, unapproved bool
	var limit int
	cmd := &cobra.Command{
		Use: "list", Short: "List transactions, newest first (last 30 days by default)", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			if since == "" {
				since = a.now().AddDate(0, 0, -30).Format("2006-01-02")
			}
			if err := checkRange(since, until); err != nil {
				return err
			}
			s, err := a.open(ctx)
			if err != nil {
				return err
			}
			var accountID, categoryID string
			if account != "" {
				accounts, err := s.Accounts(ctx, s.plan.ID)
				if err != nil {
					return err
				}
				x, err := findAccount(accounts, account)
				if err != nil {
					return err
				}
				accountID = x.ID
			}
			if category != "" {
				groups, err := s.Categories(ctx, s.plan.ID)
				if err != nil {
					return err
				}
				x, err := findCategory(groups, category)
				if err != nil {
					return err
				}
				if x.Internal && x.Name == uncategorizedName {
					return errors.New("use --uncategorized to find transactions without a category")
				}
				categoryID = x.ID
			}
			kind := ""
			if uncategorized {
				kind = "uncategorized"
			} else if unapproved {
				kind = "unapproved"
			}
			all, err := s.Transactions(ctx, s.plan.ID, since, until, kind)
			if err != nil {
				return err
			}
			all = slices.DeleteFunc(all, func(t ynab.Transaction) bool {
				if t.Deleted || (accountID != "" && t.AccountID != accountID) {
					return true
				}
				payees, text := deref(t.PayeeName), deref(t.PayeeName)+"\n"+deref(t.Memo)
				inCategory := categoryID == "" || deref(t.CategoryID) == categoryID
				for _, p := range liveSplits(t.Subtransactions) {
					payees += "\n" + deref(p.PayeeName)
					text += "\n" + deref(p.PayeeName) + "\n" + deref(p.Memo)
					inCategory = inCategory || deref(p.CategoryID) == categoryID
				}
				return !inCategory || !contains(payees, payee) || !contains(text, search)
			})
			sort.SliceStable(all, func(i, j int) bool { return all[i].Date > all[j].Date })
			found := len(all)
			if limit > 0 && found > limit {
				all = all[:limit]
			}
			if a.jsonOut {
				views := []transactionView{}
				for _, t := range all {
					views = append(views, s.transactionView(t))
				}
				return a.printJSON(s.envelope(map[string]any{"since": since, "until": until, "found": found, "transactions": views}))
			}
			t := table{head: []string{"Date", "Account", "Payee", "Category", ">Amount", "Memo", "ID"}}
			for _, x := range all {
				t.add(x.Date, x.AccountName, deref(x.PayeeName), categoryLabel(x.CategoryID, x.CategoryName, x.TransferAccountID), s.fmt.String(x.Amount), deref(x.Memo), x.ID)
				for _, p := range liveSplits(x.Subtransactions) {
					t.add("", "", "  "+deref(p.PayeeName), "  "+deref(p.CategoryName), s.fmt.String(p.Amount), deref(p.Memo), "")
				}
			}
			t.print(a.out)
			if len(all) < found {
				fmt.Fprintf(a.out, "\nShowing %d of %d. Use --limit 0 for all.\n", len(all), found)
			}
			return nil
		},
	}
	f := cmd.Flags()
	f.StringVar(&since, "since", "", "first date, YYYY-MM-DD (default 30 days ago)")
	f.StringVar(&until, "until", "", "last date, YYYY-MM-DD")
	f.StringVar(&account, "account", "", "only this account")
	f.StringVar(&category, "category", "", "only this category, including split parts")
	f.StringVar(&payee, "payee", "", "only payees containing this text")
	f.StringVar(&search, "search", "", "only payees or memos containing this text")
	f.BoolVar(&uncategorized, "uncategorized", false, "only transactions without a category")
	f.BoolVar(&unapproved, "unapproved", false, "only transactions waiting for approval")
	f.IntVar(&limit, "limit", 100, "how many to show (0 for all)")
	cmd.MarkFlagsMutuallyExclusive("uncategorized", "unapproved")
	return cmd
}

func checkRange(since, until string) error {
	if _, err := parseDate(since); err != nil {
		return err
	}
	if until == "" {
		return nil
	}
	if _, err := parseDate(until); err != nil {
		return err
	}
	if until < since {
		return errors.New("--until is before --since")
	}
	return nil
}

func (a *app) txShowCmd() *cobra.Command {
	return &cobra.Command{
		Use: "show <id>", Short: "Show one transaction", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := a.open(cmd.Context())
			if err != nil {
				return err
			}
			t, err := s.Transaction(cmd.Context(), s.plan.ID, args[0])
			if err != nil {
				return err
			}
			if a.jsonOut {
				return a.printJSON(s.envelope(map[string]any{"transaction": s.transactionView(t)}))
			}
			printChange(a, change{after: s.transactionFields(t)})
			for _, p := range liveSplits(t.Subtransactions) {
				fmt.Fprintf(a.out, "Split: %s  %s  %s\n", s.fmt.String(p.Amount), clean(deref(p.CategoryName)), clean(deref(p.Memo)))
			}
			return nil
		},
	}
}

func txDraft(t ynab.Transaction) draft {
	return draft{t.AccountID, t.AccountName, t.Amount, t.PayeeID, t.PayeeName, t.CategoryID, t.CategoryName, t.Memo, t.FlagColor,
		t.TransferAccountID != nil, len(liveSplits(t.Subtransactions)) > 0}
}

func applyDraft(t ynab.Transaction, d draft) ynab.Transaction {
	t.AccountID, t.AccountName, t.Amount, t.PayeeID, t.PayeeName = d.accountID, d.accountName, d.amount, d.payeeID, d.payeeName
	t.CategoryID, t.CategoryName, t.Memo, t.FlagColor = d.categoryID, d.categoryName, d.memo, d.flag
	return t
}

func (a *app) txAddCmd() *cobra.Command {
	var e entry
	var yes, cleared, approve bool
	cmd := &cobra.Command{
		Use:   "add",
		Short: "Add a transaction",
		Long: `Add a transaction. It waits for your approval in YNAB unless you add
--approve. For future dates, use "ynab-cli scheduled add".`,
		Example: `  ynab-cli tx add --account Checking --outflow 42.50 --payee "Corner Store" --category Groceries
  ynab-cli tx add --account Checking --outflow 200 --transfer-to Savings --yes`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			t := ynab.Transaction{Date: a.today(), Cleared: "uncleared", Approved: approve}
			if e.date != "" {
				t.Date = e.date
			}
			if err := a.checkPast(t.Date); err != nil {
				return err
			}
			s, err := a.openForEdit(cmd)
			if err != nil {
				return err
			}
			d := draft{}
			body, err := e.resolve(cmd, s, &d)
			if err != nil {
				return err
			}
			if cleared {
				t.Cleared = "cleared"
			}
			body["date"], body["cleared"], body["approved"] = t.Date, t.Cleared, t.Approved
			return a.run(s, change{
				action: "Add transaction", after: s.transactionFields(applyDraft(t, d)),
				apply: func() ([]field, error) {
					saved, err := s.CreateTransaction(cmd.Context(), s.plan.ID, body)
					return s.transactionFields(saved), err
				},
			}, yes)
		},
	}
	e.flags(cmd, true)
	cmd.Flags().BoolVar(&cleared, "cleared", false, "mark as cleared")
	cmd.Flags().BoolVar(&approve, "approve", false, "mark as approved")
	addYes(cmd, &yes)
	return cmd
}

func (a *app) checkPast(date string) error {
	if _, err := parseDate(date); err != nil {
		return err
	}
	if date > a.today() {
		return errors.New("that date is in the future; use `ynab-cli scheduled add` instead")
	}
	return nil
}

func (a *app) txUpdateCmd() *cobra.Command {
	var e entry
	var yes, cleared, approve bool
	cmd := &cobra.Command{
		Use: "update <id>", Short: "Change a transaction", Args: cobra.ExactArgs(1),
		Example: `  ynab-cli tx update <id> --category Groceries --approve --yes`,
		RunE: func(cmd *cobra.Command, args []string) error {
			set := cmd.Flags().Changed
			s, err := a.openForEdit(cmd)
			if err != nil {
				return err
			}
			old, err := s.Transaction(cmd.Context(), s.plan.ID, args[0])
			if err != nil {
				return err
			}
			d := txDraft(old)
			if d.split && set("date") {
				return errors.New("YNAB does not allow the date of a split transaction to be changed through its API")
			}
			body, err := e.resolve(cmd, s, &d)
			if err != nil {
				return err
			}
			next := applyDraft(old, d)
			if set("date") {
				if err := a.checkPast(e.date); err != nil {
					return err
				}
				next.Date = e.date
				body["date"] = e.date
			}
			if set("cleared") {
				next.Cleared = "uncleared"
				if cleared {
					next.Cleared = "cleared"
				}
				body["cleared"] = next.Cleared
			}
			if set("approve") {
				next.Approved = approve
				body["approved"] = approve
			}
			if len(body) == 0 {
				return errors.New("nothing to change; add at least one option such as --category")
			}
			return a.run(s, change{
				action: "Update transaction", before: s.transactionFields(old), after: s.transactionFields(next), warnings: txWarnings(old),
				apply: func() ([]field, error) {
					saved, err := s.UpdateTransaction(cmd.Context(), s.plan.ID, old.ID, body)
					return s.transactionFields(saved), err
				},
			}, yes)
		},
	}
	e.flags(cmd, false)
	cmd.Flags().BoolVar(&cleared, "cleared", false, "mark as cleared (--cleared=false for uncleared)")
	cmd.Flags().BoolVar(&approve, "approve", false, "mark as approved (--approve=false to undo)")
	addYes(cmd, &yes)
	return cmd
}

func txWarnings(t ynab.Transaction) []string {
	var w []string
	if t.Cleared == "reconciled" {
		w = append(w, "this transaction is reconciled, so changing it can put the account out of step with your bank.")
	}
	if t.TransferAccountID != nil {
		w = append(w, "this is a transfer, so the matching transaction in the other account is affected too.")
	}
	if n := len(liveSplits(t.Subtransactions)); n > 0 {
		w = append(w, fmt.Sprintf("this transaction is split into %d parts.", n))
	}
	return w
}

func (a *app) txDeleteCmd() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use: "delete <id>", Short: "Delete a transaction", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			s, err := a.openForEdit(cmd)
			if err != nil {
				return err
			}
			old, err := s.Transaction(cmd.Context(), s.plan.ID, args[0])
			if err != nil {
				return err
			}
			return a.run(s, change{
				action: "Delete transaction", before: s.transactionFields(old), warnings: txWarnings(old),
				apply: func() ([]field, error) {
					_, err := s.DeleteTransaction(cmd.Context(), s.plan.ID, old.ID)
					return nil, err
				},
			}, yes)
		},
	}
	addYes(cmd, &yes)
	return cmd
}
