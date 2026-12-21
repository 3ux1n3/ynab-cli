package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/3ux1n3/ynab-cli/internal/ynab"
	"github.com/spf13/cobra"
)

// field is one line of a preview.
type field struct{ name, value string }

// change is an edit that is shown first and only applied with --yes.
type change struct {
	action        string // e.g. "Delete transaction"
	before, after []field
	warnings      []string
	apply         func() ([]field, error)
}

func toMap(fields []field) map[string]string {
	if fields == nil {
		return nil
	}
	m := map[string]string{}
	for _, f := range fields {
		m[strings.ReplaceAll(strings.ToLower(f.name), " ", "_")] = f.value
	}
	return m
}

func (a *app) run(s *session, c change, yes bool) error {
	result := map[string]any{"action": strings.ToLower(c.action), "applied": false, "before": toMap(c.before), "after": toMap(c.after), "warnings": append([]string{}, c.warnings...)}
	if !a.jsonOut {
		fmt.Fprintf(a.out, "%s in %s\n\n", c.action, clean(s.plan.Name))
		printChange(a, c)
		for _, w := range c.warnings {
			fmt.Fprintln(a.out, "\nNote:", clean(w))
		}
	}
	if !yes {
		if a.jsonOut {
			return a.printJSON(s.envelope(result))
		}
		fmt.Fprintln(a.out, "\nPreview only, nothing was changed. Run it again with --yes to apply.")
		return nil
	}
	after, err := c.apply()
	if err != nil {
		return err
	}
	if a.jsonOut {
		result["applied"] = true
		result["after"] = toMap(after)
		return a.printJSON(s.envelope(result))
	}
	fmt.Fprintln(a.out, "\nDone.")
	// YNAB can adjust what it saves, so say so when it differs.
	for _, f := range after {
		i := slices.IndexFunc(c.after, func(x field) bool { return x.name == f.name })
		if f.name != "ID" && i >= 0 && strings.TrimSuffix(c.after[i].value, newPayee) != f.value {
			fmt.Fprintf(a.out, "YNAB saved %s as %q.\n", f.name, clean(f.value))
		}
		if f.name == "ID" && c.before == nil {
			fmt.Fprintln(a.out, "ID:", clean(f.value))
		}
	}
	return nil
}

func printChange(a *app, c change) {
	if c.before != nil && c.after != nil {
		t := table{head: []string{"Field", "Before", "After"}}
		for i, f := range c.before {
			mark := ""
			if c.after[i].value != f.value {
				mark = c.after[i].value
				if mark == "" {
					mark = "(empty)"
				}
			}
			t.add(f.name, f.value, mark)
		}
		t.print(a.out)
		return
	}
	fields := c.after
	if fields == nil {
		fields = c.before
	}
	t := table{head: []string{"Field", "Value"}}
	for _, f := range fields {
		if f.value != "" {
			t.add(f.name, f.value)
		}
	}
	t.print(a.out)
}

// openForEdit refuses early in read-only mode, before any preview.
func (a *app) openForEdit(cmd *cobra.Command) (*session, error) {
	_, cfg, err := a.client()
	if err != nil {
		return nil, err
	}
	if a.readOnly(cfg) {
		return nil, ynab.ErrReadOnly
	}
	return a.open(cmd.Context())
}

func addYes(cmd *cobra.Command, yes *bool) {
	cmd.Flags().BoolVar(yes, "yes", false, "apply the change instead of previewing it")
}

func (a *app) assignCmd() *cobra.Command {
	var month, amount, add string
	var yes bool
	cmd := &cobra.Command{
		Use:   "assign <category>",
		Short: "Set how much is assigned to a category in a month",
		Example: `  ynab-cli categories assign Groceries --amount 500
  ynab-cli categories assign Groceries --add -50 --month 2027-01 --yes`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			m, err := a.parseMonth(month)
			if err != nil {
				return err
			}
			s, err := a.openForEdit(cmd)
			if err != nil {
				return err
			}
			groups, err := s.Categories(ctx, s.plan.ID)
			if err != nil {
				return err
			}
			cat, err := findCategory(groups, args[0])
			if err != nil {
				return err
			}
			if cat.Internal {
				return fmt.Errorf("%q is managed by YNAB and cannot be assigned money", cat.Name)
			}
			group := cat.GroupName
			cat, err = s.MonthCategory(ctx, s.plan.ID, m, cat.ID)
			if err != nil {
				return err
			}
			value, delta := amount, cmd.Flags().Changed("add")
			if delta {
				value = add
			}
			target, err := parseSigned(s, value)
			if err != nil {
				return err
			}
			if delta {
				target += cat.Budgeted
			}
			view := func(c ynab.Category) []field {
				return []field{{"Category", group + "/" + c.Name}, {"Month", m[:7]}, {"Assigned", s.dec(c.Budgeted)}, {"Available", s.dec(c.Balance)}}
			}
			after := cat
			after.Budgeted = target
			after.Balance += target - cat.Budgeted
			return a.run(s, change{
				action: "Assign money", before: view(cat), after: view(after),
				apply: func() ([]field, error) {
					saved, err := s.Assign(ctx, s.plan.ID, m, cat.ID, target)
					return view(saved), err
				},
			}, yes)
		},
	}
	f := cmd.Flags()
	f.StringVar(&month, "month", "current", "month as YYYY-MM")
	f.StringVar(&amount, "amount", "", "new total assigned for the month")
	f.StringVar(&add, "add", "", "amount to add to what is assigned (negative to remove)")
	cmd.MarkFlagsMutuallyExclusive("amount", "add")
	cmd.MarkFlagsOneRequired("amount", "add")
	addYes(cmd, &yes)
	return cmd
}

// entry holds the flags shared by transactions and scheduled transactions.
type entry struct {
	account, outflow, inflow, payee, transferTo, category, date, memo, flag string
}

func (e *entry) flags(cmd *cobra.Command, adding bool) {
	f := cmd.Flags()
	f.StringVar(&e.account, "account", "", "account name or id")
	f.StringVar(&e.outflow, "outflow", "", "amount leaving the account, e.g. 42.50")
	f.StringVar(&e.inflow, "inflow", "", "amount entering the account")
	f.StringVar(&e.payee, "payee", "", "payee name or id; a new name creates a payee")
	f.StringVar(&e.category, "category", "", `category name, id or Group/Name; "none" for no category`)
	f.StringVar(&e.date, "date", "", "date as YYYY-MM-DD")
	f.StringVar(&e.memo, "memo", "", "memo")
	f.StringVar(&e.flag, "flag", "", "red, orange, yellow, green, blue, purple or none")
	cmd.MarkFlagsMutuallyExclusive("outflow", "inflow")
	if adding {
		f.StringVar(&e.transferTo, "transfer-to", "", "make this a transfer to another account")
		cmd.MarkFlagRequired("account")
		cmd.MarkFlagsOneRequired("outflow", "inflow")
		cmd.MarkFlagsMutuallyExclusive("payee", "transfer-to")
	}
}

const newPayee = " (new payee)"

// uncategorizedName is what YNAB calls a missing category.
const uncategorizedName = "Uncategorized"

// categoryLabel leaves the category blank for transfers without one. YNAB
// labels those Uncategorized too, although they need no category.
func categoryLabel(id, name, transferAccountID *string) string {
	if id == nil && transferAccountID != nil {
		return ""
	}
	return deref(name)
}

// draft is the shared, editable part of both kinds of transaction.
type draft struct {
	accountID, accountName string
	amount                 int64
	payeeID, payeeName     *string
	categoryID             *string
	categoryName           *string
	memo, flag             *string
	transfer, split        bool
}

// resolve applies the flags that were given to d, looking names up in YNAB.
// The returned fields are ready to send.
func (e *entry) resolve(cmd *cobra.Command, s *session, d *draft) (map[string]any, error) {
	ctx := cmd.Context()
	set := cmd.Flags().Changed
	out := map[string]any{}
	if d.split && (set("outflow") || set("inflow") || set("category")) {
		return nil, errors.New("YNAB does not allow the amount or category of a split transaction to be changed through its API")
	}
	if d.transfer && (set("payee") || set("account")) {
		return nil, errors.New("the payee and account of a transfer cannot be changed here; delete it and add a new one")
	}

	for name, sign := range map[string]int64{"outflow": -1, "inflow": 1} {
		if !set(name) {
			continue
		}
		m, err := parseAmount(s, cmd.Flag(name).Value.String())
		if err != nil {
			return nil, err
		}
		d.amount = sign * m
		out["amount"] = d.amount
	}

	var accounts []ynab.Account
	if set("account") || set("transfer-to") || set("category") {
		var err error
		if accounts, err = s.Accounts(ctx, s.plan.ID); err != nil {
			return nil, err
		}
		accounts = slices.DeleteFunc(accounts, func(x ynab.Account) bool { return x.Deleted })
	}
	if set("account") {
		acct, err := findAccount(accounts, e.account)
		if err != nil {
			return nil, err
		}
		if acct.Closed {
			return nil, fmt.Errorf("account %q is closed", acct.Name)
		}
		d.accountID, d.accountName = acct.ID, acct.Name
		out["account_id"] = acct.ID
	}
	onBudget := func(id string) bool {
		i := slices.IndexFunc(accounts, func(x ynab.Account) bool { return x.ID == id })
		return i < 0 || accounts[i].OnBudget
	}

	if set("transfer-to") {
		to, err := findAccount(accounts, e.transferTo)
		if err != nil {
			return nil, err
		}
		switch {
		case to.ID == d.accountID:
			return nil, errors.New("a transfer needs two different accounts")
		case to.Closed || to.TransferPayeeID == nil:
			return nil, fmt.Errorf("account %q cannot receive transfers", to.Name)
		case set("category") && onBudget(d.accountID) && to.OnBudget:
			return nil, errors.New("a transfer between two budget accounts has no category")
		}
		d.transfer = true
		d.payeeID, d.payeeName = to.TransferPayeeID, ptr("Transfer : "+to.Name)
		out["payee_id"] = *to.TransferPayeeID
	}

	if set("payee") {
		if err := checkLength("payee", e.payee, 200); err != nil {
			return nil, err
		}
		payees, err := s.Payees(ctx, s.plan.ID)
		if err != nil {
			return nil, err
		}
		name := strings.TrimSpace(e.payee)
		if name == "" {
			return nil, errors.New("the payee cannot be empty")
		}
		i := slices.IndexFunc(payees, func(p ynab.Payee) bool {
			return !p.Deleted && (p.ID == name || strings.EqualFold(p.Name, name))
		})
		switch {
		case i >= 0 && payees[i].TransferAccountID != nil, i < 0 && strings.HasPrefix(strings.ToLower(name), "transfer :"):
			return nil, errors.New("to make a transfer, use --transfer-to when adding a transaction")
		case i >= 0:
			d.payeeID, d.payeeName = &payees[i].ID, &payees[i].Name
			out["payee_id"] = payees[i].ID
		default:
			d.payeeID, d.payeeName = nil, ptr(name+newPayee)
			out["payee_id"], out["payee_name"] = nil, name
		}
	}

	if set("category") {
		if strings.EqualFold(e.category, "none") || strings.EqualFold(e.category, uncategorizedName) {
			d.categoryID, d.categoryName = nil, ptr(uncategorizedName)
			out["category_id"] = nil
		} else {
			if !onBudget(d.accountID) {
				return nil, errors.New("transactions in a tracking account have no category")
			}
			groups, err := s.Categories(ctx, s.plan.ID)
			if err != nil {
				return nil, err
			}
			cat, err := findCategory(groups, e.category)
			if err != nil {
				return nil, err
			}
			if cat.GroupName == "Credit Card Payments" {
				return nil, errors.New("YNAB does not allow credit card payment categories here; add a transfer to the card with --transfer-to")
			}
			d.categoryID, d.categoryName = &cat.ID, &cat.Name
			out["category_id"] = cat.ID
		}
	}

	if set("memo") {
		if err := checkLength("memo", e.memo, 500); err != nil {
			return nil, err
		}
		d.memo = ptr(e.memo)
		out["memo"] = e.memo
	}
	if set("flag") {
		switch e.flag {
		case "none", "":
			d.flag = nil
			out["flag_color"] = nil
		case "red", "orange", "yellow", "green", "blue", "purple":
			d.flag = ptr(e.flag)
			out["flag_color"] = e.flag
		default:
			return nil, fmt.Errorf("unknown flag color %q", e.flag)
		}
	}
	return out, nil
}

func ptr[T any](v T) *T { return &v }

func checkLength(what, s string, limit int) error {
	if utf8.RuneCountInString(s) > limit {
		return fmt.Errorf("the %s is longer than %d characters", what, limit)
	}
	return nil
}
