package ynab

import "github.com/3ux1n3/ynab-cli/internal/money"

// All amounts are milliunits, exactly as YNAB sends them.

type Plan struct {
	ID             string        `json:"id"`
	Name           string        `json:"name"`
	LastModifiedOn string        `json:"last_modified_on"`
	FirstMonth     string        `json:"first_month"`
	LastMonth      string        `json:"last_month"`
	CurrencyFormat *money.Format `json:"currency_format"`
}

type Account struct {
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	Type             string  `json:"type"`
	OnBudget         bool    `json:"on_budget"`
	Closed           bool    `json:"closed"`
	Balance          int64   `json:"balance"`
	ClearedBalance   int64   `json:"cleared_balance"`
	UnclearedBalance int64   `json:"uncleared_balance"`
	TransferPayeeID  *string `json:"transfer_payee_id"`
	Deleted          bool    `json:"deleted"`
}

type CategoryGroup struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Hidden     bool       `json:"hidden"`
	Internal   bool       `json:"internal"`
	Deleted    bool       `json:"deleted"`
	Categories []Category `json:"categories"`
}

type Category struct {
	ID              string  `json:"id"`
	CategoryGroupID string  `json:"category_group_id"`
	GroupName       string  `json:"category_group_name"`
	Name            string  `json:"name"`
	Hidden          bool    `json:"hidden"`
	Internal        bool    `json:"internal"`
	Budgeted        int64   `json:"budgeted"`
	Activity        int64   `json:"activity"`
	Balance         int64   `json:"balance"`
	GoalType        *string `json:"goal_type"`
	GoalTarget      *int64  `json:"goal_target"`
	GoalUnderFunded *int64  `json:"goal_under_funded"`
	Deleted         bool    `json:"deleted"`
}

type Payee struct {
	ID                string  `json:"id"`
	Name              string  `json:"name"`
	TransferAccountID *string `json:"transfer_account_id"`
	Deleted           bool    `json:"deleted"`
}

type Month struct {
	Month        string     `json:"month"`
	Income       int64      `json:"income"`
	Budgeted     int64      `json:"budgeted"`
	Activity     int64      `json:"activity"`
	ToBeBudgeted int64      `json:"to_be_budgeted"`
	AgeOfMoney   *int       `json:"age_of_money"`
	Deleted      bool       `json:"deleted"`
	Categories   []Category `json:"categories"`
}

type Transaction struct {
	ID                string           `json:"id"`
	Date              string           `json:"date"`
	Amount            int64            `json:"amount"`
	Memo              *string          `json:"memo"`
	Cleared           string           `json:"cleared"`
	Approved          bool             `json:"approved"`
	FlagColor         *string          `json:"flag_color"`
	AccountID         string           `json:"account_id"`
	AccountName       string           `json:"account_name"`
	PayeeID           *string          `json:"payee_id"`
	PayeeName         *string          `json:"payee_name"`
	CategoryID        *string          `json:"category_id"`
	CategoryName      *string          `json:"category_name"`
	TransferAccountID *string          `json:"transfer_account_id"`
	Deleted           bool             `json:"deleted"`
	Subtransactions   []Subtransaction `json:"subtransactions"`
}

type Subtransaction struct {
	ID                string  `json:"id"`
	Amount            int64   `json:"amount"`
	Memo              *string `json:"memo"`
	PayeeID           *string `json:"payee_id"`
	PayeeName         *string `json:"payee_name"`
	CategoryID        *string `json:"category_id"`
	CategoryName      *string `json:"category_name"`
	TransferAccountID *string `json:"transfer_account_id"`
	Deleted           bool    `json:"deleted"`
}

type Scheduled struct {
	ID                string           `json:"id"`
	DateFirst         string           `json:"date_first"`
	DateNext          string           `json:"date_next"`
	Frequency         string           `json:"frequency"`
	Amount            int64            `json:"amount"`
	Memo              *string          `json:"memo"`
	FlagColor         *string          `json:"flag_color"`
	AccountID         string           `json:"account_id"`
	AccountName       string           `json:"account_name"`
	PayeeID           *string          `json:"payee_id"`
	PayeeName         *string          `json:"payee_name"`
	CategoryID        *string          `json:"category_id"`
	CategoryName      *string          `json:"category_name"`
	TransferAccountID *string          `json:"transfer_account_id"`
	Deleted           bool             `json:"deleted"`
	Subtransactions   []Subtransaction `json:"subtransactions"`
}
