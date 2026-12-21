package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/3ux1n3/ynab-cli/internal/config"
	"github.com/3ux1n3/ynab-cli/internal/ynab"
	"github.com/zalando/go-keyring"
)

// Everything below is made up. Never put real YNAB data in this repository.
var fixtures = map[string]string{
	"GET /plans": `{"plans":[
		{"id":"plan-1","name":"Home","currency_format":{"iso_code":"USD","decimal_digits":2,"decimal_separator":".","symbol_first":true,"group_separator":",","currency_symbol":"$","display_symbol":true}},
		{"id":"plan-2","name":"Other","currency_format":null}]}`,
	"GET /plans/plan-1/accounts": `{"accounts":[
		{"id":"chk","name":"Checking","type":"checking","on_budget":true,"balance":1234560,"cleared_balance":1234560,"transfer_payee_id":"tp-chk"},
		{"id":"sav","name":"Savings","type":"savings","on_budget":true,"balance":5000000,"transfer_payee_id":"tp-sav"},
		{"id":"brk","name":"Brokerage","type":"otherAsset","on_budget":false,"balance":100000,"transfer_payee_id":"tp-brk"},
		{"id":"old","name":"Old","type":"checking","on_budget":true,"closed":true,"balance":0,"transfer_payee_id":"tp-old"}]}`,
	"GET /plans/plan-1/categories": `{"category_groups":[
		{"id":"g0","name":"Internal Master Category","internal":true,"categories":[{"id":"rta","name":"Inflow: Ready to Assign","internal":true},{"id":"unc","name":"Uncategorized","internal":true}]},
		{"id":"g1","name":"Needs","internal":true,"categories":[{"id":"gro","name":"🛒 Groceries"},{"id":"gift1","name":"Gifts"}]},
		{"id":"g2","name":"Wants","categories":[{"id":"gift2","name":"Gifts"},{"id":"fun","name":"Fun"}]},
		{"id":"g3","name":"Credit Card Payments","categories":[{"id":"cc","name":"Visa"}]}]}`,
	"GET /plans/plan-1/payees":                           `{"payees":[{"id":"p-shop","name":"Corner Store"},{"id":"tp-sav","name":"Transfer : Savings","transfer_account_id":"sav"}]}`,
	"GET /plans/plan-1/months/2026-12-01/categories/gro": `{"category":{"id":"gro","name":"🛒 Groceries","budgeted":100000,"activity":-40000,"balance":60000}}`,
	"GET /plans/plan-1/transactions": `{"transactions":[
		{"id":"t1","date":"2026-12-02","amount":-42500,"account_id":"chk","account_name":"Checking","payee_name":"Corner Store","category_id":"gro","category_name":"🛒 Groceries","cleared":"cleared","approved":true},
		{"id":"t2","date":"2026-12-03","amount":2500,"account_id":"chk","account_name":"Checking","payee_name":"Corner Store","category_id":"gro","category_name":"🛒 Groceries","memo":"refund"},
		{"id":"t3","date":"2026-12-04","amount":3000000,"account_id":"chk","account_name":"Checking","payee_name":"Employer","category_id":"rta","category_name":"Inflow: Ready to Assign"},
		{"id":"t4","date":"2026-12-05","amount":-200000,"account_id":"chk","account_name":"Checking","payee_name":"Transfer : Savings","category_name":"Uncategorized","transfer_account_id":"sav"},
		{"id":"t5","date":"2026-12-05","amount":200000,"account_id":"sav","account_name":"Savings","payee_name":"Transfer : Checking","transfer_account_id":"chk"},
		{"id":"t6","date":"2026-12-06","amount":-30000,"account_id":"chk","account_name":"Checking","payee_name":"Big Shop","category_name":"Split","subtransactions":[
			{"id":"s1","amount":-10000,"category_id":"gro","category_name":"🛒 Groceries"},
			{"id":"s2","amount":-20000,"category_id":"fun","category_name":"Fun"},
			{"id":"s3","amount":-999000,"category_id":"fun","category_name":"Fun","deleted":true}]},
		{"id":"t7","date":"2026-12-07","amount":-5000,"account_id":"chk","account_name":"Checking","payee_name":"\u001b[31mEvil","category_id":"unc","category_name":"Uncategorized"},
		{"id":"t8","date":"2026-12-07","amount":-70000,"account_id":"brk","account_name":"Brokerage","payee_name":"Market"},
		{"id":"t9","date":"2026-12-08","amount":-60000,"account_id":"chk","account_name":"Checking","payee_name":"Transfer : Brokerage","transfer_account_id":"brk","category_id":"fun","category_name":"Fun"}]}`,
	"GET /plans/plan-1/transactions/t1":           `{"transaction":{"id":"t1","date":"2026-12-02","amount":-42500,"account_id":"chk","account_name":"Checking","payee_name":"Corner Store","payee_id":"p-shop","category_id":"gro","category_name":"🛒 Groceries","cleared":"reconciled","approved":true}}`,
	"GET /plans/plan-1/transactions/t4":           `{"transaction":{"id":"t4","date":"2026-12-05","amount":-200000,"account_id":"chk","account_name":"Checking","transfer_account_id":"sav"}}`,
	"GET /plans/plan-1/transactions/t6":           `{"transaction":{"id":"t6","date":"2026-12-06","amount":-30000,"account_id":"chk","subtransactions":[{"id":"s1","amount":-30000}]}}`,
	"GET /plans/plan-1/scheduled_transactions/s1": `{"scheduled_transaction":{"id":"s1","date_next":"2027-01-05","frequency":"monthly","amount":-15000,"account_id":"chk","account_name":"Checking","payee_id":"p-shop","payee_name":"Corner Store","category_id":"fun","category_name":"Fun","memo":"keep me","flag_color":"red"}}`,
}

type fake struct {
	t      *testing.T
	app    *app
	out    bytes.Buffer
	env    map[string]string
	edits  []string // "METHOD /path body"
	status int      // when set, edits fail with this status
}

func setup(t *testing.T) *fake {
	keyring.MockInit()
	f := &fake{t: t, env: map[string]string{envToken: "test-token", envPlan: "Home"}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			w.WriteHeader(401)
			fmt.Fprint(w, `{"error":{"detail":"Unauthorized"}}`)
			return
		}
		if r.Method != "GET" {
			b, _ := io.ReadAll(r.Body)
			f.edits = append(f.edits, strings.TrimSpace(r.Method+" "+r.URL.Path+" "+string(b)))
			if f.status != 0 {
				w.WriteHeader(f.status)
				fmt.Fprint(w, `{"error":{"detail":"nope"}}`)
				return
			}
			fmt.Fprint(w, `{"data":{"transaction":{"id":"new"},"scheduled_transaction":{"id":"new"},"category":{"id":"gro"}}}`)
			return
		}
		body, ok := fixtures["GET "+r.URL.Path]
		if !ok {
			w.WriteHeader(404)
			fmt.Fprint(w, `{"error":{"detail":"not found"}}`)
			return
		}
		fmt.Fprintf(w, `{"data":%s}`, body)
	}))
	t.Cleanup(srv.Close)
	f.app = &app{in: strings.NewReader(""), out: &f.out, err: io.Discard,
		now:    func() time.Time { return time.Date(2026, 12, 21, 9, 0, 0, 0, time.Local) },
		getenv: func(k string) string { return f.env[k] }, configPath: filepath.Join(t.TempDir(), "x", "config.json"), baseURL: srv.URL}
	return f
}

func (f *fake) run(args ...string) (string, error) {
	f.out.Reset()
	f.app.planFlag, f.app.jsonOut, f.app.readOnlyFlag = "", false, false
	root := f.app.root()
	root.SetArgs(args)
	err := root.ExecuteContext(context.Background())
	return f.out.String(), err
}

func (f *fake) ok(args ...string) string {
	f.t.Helper()
	out, err := f.run(args...)
	if err != nil {
		f.t.Fatalf("%v: %v", args, err)
	}
	return out
}

func (f *fake) fails(want string, args ...string) {
	f.t.Helper()
	if _, err := f.run(args...); err == nil || !strings.Contains(err.Error(), want) {
		f.t.Errorf("%v: error = %v; want one containing %q", args, err, want)
	}
}

func (f *fake) edited(want ...string) {
	f.t.Helper()
	if fmt.Sprint(f.edits) != fmt.Sprint(want) {
		f.t.Errorf("edits sent:\n%s\nwant:\n%s", strings.Join(f.edits, "\n"), strings.Join(want, "\n"))
	}
	f.edits = nil
}

func TestEditsArePreviewsWithoutYes(t *testing.T) {
	f := setup(t)
	for _, args := range [][]string{
		{"tx", "add", "--account", "Checking", "--outflow", "5"},
		{"tx", "update", "t1", "--memo", "x"},
		{"tx", "delete", "t1"},
		{"scheduled", "add", "--account", "Checking", "--outflow", "5", "--date", "2027-01-01"},
		{"scheduled", "update", "s1", "--outflow", "5"},
		{"scheduled", "delete", "s1"},
		{"categories", "assign", "Groceries", "--amount", "5"},
	} {
		if out := f.ok(args...); !strings.Contains(out, "nothing was changed") {
			t.Errorf("%v: no preview notice in %q", args, out)
		}
		var v struct{ Applied *bool }
		if err := json.Unmarshal([]byte(f.ok(append(args, "--json")...)), &v); err != nil || v.Applied == nil || *v.Applied {
			t.Errorf("%v: JSON preview wrong: %v", args, err)
		}
	}
	f.edited()
}

func TestReadOnlyBlocksEdits(t *testing.T) {
	edit := []string{"tx", "delete", "t1", "--yes"}
	f := setup(t)
	f.fails("read-only", append(edit, "--read-only")...)
	f.env[envReadOnly] = "1"
	f.fails("read-only", edit...)
	f.ok("accounts")
	f.env[envReadOnly] = ""
	f.ok("read-only", "on")
	f.fails("read-only", edit...)
	f.env[envReadOnly] = "0" // must not override the saved setting
	f.fails("read-only", edit...)
	f.fails("read-only", append(edit, "--read-only=false")...)
	f.edited()
	f.ok("read-only", "off")
	f.ok(edit...)
	f.edited("DELETE /plans/plan-1/transactions/t1")

	// The client refuses too, whatever a command does.
	c := ynab.New("test-token", f.app.baseURL, "test", true)
	if _, err := c.DeleteTransaction(context.Background(), "plan-1", "t1"); err != ynab.ErrReadOnly {
		t.Errorf("client error = %v", err)
	}
	f.edited()
}

func TestEditRequests(t *testing.T) {
	f := setup(t)
	f.ok("tx", "add", "--account", "checking", "--outflow", "42.50", "--payee", "corner store", "--category", "Groceries", "--yes")
	f.edited(`POST /plans/plan-1/transactions {"transaction":{"account_id":"chk","amount":-42500,"approved":false,"category_id":"gro","cleared":"uncleared","date":"2026-12-21","payee_id":"p-shop"}}`)
	f.ok("tx", "add", "--account", "Checking", "--inflow", "1", "--payee", "New Place", "--yes")
	f.edited(`POST /plans/plan-1/transactions {"transaction":{"account_id":"chk","amount":1000,"approved":false,"cleared":"uncleared","date":"2026-12-21","payee_id":null,"payee_name":"New Place"}}`)
	f.ok("tx", "add", "--account", "Checking", "--outflow", "200", "--transfer-to", "Savings", "--yes")
	f.edited(`POST /plans/plan-1/transactions {"transaction":{"account_id":"chk","amount":-200000,"approved":false,"cleared":"uncleared","date":"2026-12-21","payee_id":"tp-sav"}}`)
	// Only changed fields are sent.
	f.ok("tx", "update", "t1", "--category", "Wants/Gifts", "--yes")
	f.edited(`PUT /plans/plan-1/transactions/t1 {"transaction":{"category_id":"gift2"}}`)
	// Scheduled updates replace the whole item, so every field is kept.
	f.ok("scheduled", "update", "s1", "--outflow", "20", "--yes")
	f.edited(`PUT /plans/plan-1/scheduled_transactions/s1 {"scheduled_transaction":{"account_id":"chk","amount":-20000,"category_id":"fun","date":"2027-01-05","flag_color":"red","frequency":"monthly","memo":"keep me","payee_id":"p-shop"}}`)
	f.ok("categories", "assign", "Groceries", "--add", "-25", "--yes")
	f.edited(`PATCH /plans/plan-1/months/2026-12-01/categories/gro {"category":{"budgeted":75000}}`)
	f.ok("categories", "assign", "Groceries", "--amount", "0", "--yes")
	f.edited(`PATCH /plans/plan-1/months/2026-12-01/categories/gro {"category":{"budgeted":0}}`)
}

func TestUnsafeInputIsRefused(t *testing.T) {
	f := setup(t)
	add := func(more ...string) []string {
		return append([]string{"tx", "add", "--account", "Checking", "--yes"}, more...)
	}
	f.fails("invalid amount", add("--outflow", "-5")...)
	f.fails("invalid amount", add("--outflow", "1,000")...)
	f.fails("none of the others can be", add("--outflow", "5", "--inflow", "5")...)
	f.fails("more than one category", add("--outflow", "5", "--category", "Gifts")...)
	f.fails("did you mean", add("--outflow", "5", "--category", "Grocer")...)
	f.fails("--transfer-to", add("--outflow", "5", "--category", "Visa")...)
	f.fails("--transfer-to", add("--outflow", "5", "--payee", "Transfer : Savings")...)
	f.fails("no category", add("--outflow", "5", "--transfer-to", "Savings", "--category", "Fun")...)
	f.fails("two different", add("--outflow", "5", "--transfer-to", "Checking")...)
	f.fails("future", add("--outflow", "5", "--date", "2026-12-22")...)
	f.fails("invalid date", add("--outflow", "5", "--date", "2026-02-30")...)
	f.fails("closed", "tx", "add", "--account", "Old", "--outflow", "5", "--yes")
	f.fails("tracking account", "tx", "add", "--account", "Brokerage", "--outflow", "5", "--category", "Fun", "--yes")
	f.fails("split", "tx", "update", "t6", "--outflow", "5", "--yes")
	f.fails("transfer", "tx", "update", "t4", "--payee", "Corner Store", "--yes")
	f.fails("nothing to change", "tx", "update", "t1", "--yes")
	f.fails("future date", "scheduled", "add", "--account", "Checking", "--outflow", "5", "--date", "2026-12-21", "--yes")
	f.fails("managed by YNAB", "categories", "assign", "Uncategorized", "--amount", "5", "--yes")
	for _, id := range []string{"..", "../accounts", "t1/x", "t1?x=1", ""} {
		f.fails("invalid id", "tx", "delete", id, "--yes")
	}
	f.edited()
}

func TestFailedEditIsNotRetried(t *testing.T) {
	f := setup(t)
	f.status = 503
	f.fails("may or may not have been saved", "tx", "delete", "t1", "--yes")
	f.edited("DELETE /plans/plan-1/transactions/t1")
	f.status = 400
	if _, err := f.run("tx", "delete", "t1", "--yes"); err == nil || strings.Contains(err.Error(), "may or may not") {
		t.Errorf("error = %v", err)
	}
}

func TestPreviewWarnings(t *testing.T) {
	f := setup(t)
	if out := f.ok("tx", "delete", "t1"); !strings.Contains(out, "reconciled") {
		t.Error("no reconciled warning")
	}
	if out := f.ok("tx", "delete", "t4"); !strings.Contains(out, "other account") {
		t.Error("no transfer warning")
	}
	if out := f.ok("tx", "add", "--account", "Checking", "--outflow", "1", "--payee", "Newcomer"); !strings.Contains(out, "Newcomer (new payee)") {
		t.Error("new payee not marked")
	}
}

func TestSpendingReport(t *testing.T) {
	f := setup(t)
	report := func(by string) (map[string]string, string) {
		var v struct {
			Spending []struct{ Name, Spent string }
			Total    string
			Currency string
		}
		if err := json.Unmarshal([]byte(f.ok("report", "spending", "--json", "--by", by)), &v); err != nil {
			t.Fatal(err)
		}
		if v.Currency != "USD" {
			t.Errorf("currency = %q", v.Currency)
		}
		m := map[string]string{}
		for _, r := range v.Spending {
			m[r.Name] = r.Spent
		}
		return m, v.Total
	}
	// 42.50 - 2.50 refund + 10 split; 20 split + 60 to a tracking account.
	for by, want := range map[string]map[string]string{
		"category": {"Needs/🛒 Groceries": "50.00", "Wants/Fun": "80.00", "Uncategorized": "5.00"},
		"group":    {"Needs": "50.00", "Wants": "80.00", "Uncategorized": "5.00"},
		"payee":    {"Corner Store": "40.00", "Big Shop": "30.00", "Transfer : Brokerage": "60.00", "\x1b[31mEvil": "5.00"},
		"month":    {"2026-12": "135.00"},
	} {
		got, total := report(by)
		if fmt.Sprint(got) != fmt.Sprint(want) || total != "135.00" {
			t.Errorf("by %s: %v total %s; want %v total 135.00", by, got, total, want)
		}
	}
}

func TestListFiltersAndOutput(t *testing.T) {
	f := setup(t)
	if out := f.ok("tx", "list"); strings.Contains(out, "\x1b") || !strings.Contains(out, "-$42.50") {
		t.Errorf("table not clean:\n%q", out)
	}
	if out := f.ok("tx", "list", "--payee", "Transfer : Savings"); strings.Contains(out, "Uncategorized") {
		t.Error("a transfer without a category was called uncategorized")
	}
	f.fails("--uncategorized", "tx", "list", "--category", "Uncategorized")
	out := f.ok("tx", "list", "--category", "Groceries")
	for id, want := range map[string]bool{"t1": true, "t2": true, "t6": true, "t9": false} {
		if strings.Contains(out, id) != want {
			t.Errorf("category filter: %s shown = %v", id, !want)
		}
	}
	if out := f.ok("tx", "list", "--limit", "1"); !strings.Contains(out, "Showing 1 of 9") {
		t.Error("a shortened list must say so")
	}
	if out := f.ok("accounts"); !strings.Contains(out, "$6,334.56") || strings.Contains(out, "Old") {
		t.Errorf("accounts:\n%s", out)
	}
}

func TestPlanChoice(t *testing.T) {
	f := setup(t)
	f.env[envPlan] = ""
	f.fails("choose a plan", "accounts")
	f.fails("no plan named", "accounts", "--plan", "Nope")
	f.ok("plans", "use", "home")
	f.ok("accounts")
	if c, _ := config.Load(f.app.configPath); c.DefaultPlanID != "plan-1" {
		t.Errorf("default plan = %q", c.DefaultPlanID)
	}
}

func TestLogin(t *testing.T) {
	f := setup(t)
	f.env[envToken] = ""
	f.fails("not signed in", "accounts")
	f.app.in = strings.NewReader("bad-token\n")
	f.fails("rejected the access token", "auth", "login")
	if _, err := keyring.Get(keychainService, keychainAccount); err == nil {
		t.Error("a rejected token was saved")
	}
	f.app.in = strings.NewReader("test-token\n")
	if out := f.ok("auth", "login"); strings.Contains(out, "test-token") {
		t.Error("the token was printed")
	}
	f.ok("accounts")
	f.ok("auth", "logout")
	f.fails("not signed in", "accounts")
}

func TestWidth(t *testing.T) {
	for s, want := range map[string]int{"abc": 3, "🛒 x": 4, "❗️ x": 4, "🍽️": 2, "👨‍👩‍👧": 2, "é": 1} {
		if got := width(s); got != want {
			t.Errorf("width(%q) = %d; want %d", s, got, want)
		}
	}
}
