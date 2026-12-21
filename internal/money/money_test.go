package money

import "testing"

func TestParse(t *testing.T) {
	good := []struct {
		in     string
		digits int
		want   int64
	}{
		{"0", 2, 0}, {"1", 2, 1000}, {"42.5", 2, 42500}, {"0.01", 2, 10},
		{"1234.56", 2, 1234560}, {"500", 0, 500000}, {"1.234", 3, 1234},
		// 0.29 is not exactly representable as a float.
		{"0.29", 2, 290}, {"9007199254740.99", 2, 9007199254740990},
	}
	for _, c := range good {
		if got, err := Parse(c.in, c.digits); err != nil || got != c.want {
			t.Errorf("Parse(%q, %d) = %d, %v; want %d", c.in, c.digits, got, err, c.want)
		}
	}
	for _, in := range []string{"", "-1", "+1", "$5", "1,234", "1.", ".5", "1e3", "1.234", "NaN", "99999999999999999999"} {
		if got, err := Parse(in, 2); err == nil {
			t.Errorf("Parse(%q) = %d; want an error", in, got)
		}
	}
	if _, err := Parse("1.5", 0); err == nil {
		t.Error("decimals accepted for a currency without them")
	}
}

func TestParseSigned(t *testing.T) {
	for in, want := range map[string]int64{"-5": -5000, "+5": 5000, "5.25": 5250} {
		if got, err := ParseSigned(in, 2); err != nil || got != want {
			t.Errorf("ParseSigned(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"--5", "+-5", "-", "- 5"} {
		if _, err := ParseSigned(in, 2); err == nil {
			t.Errorf("ParseSigned(%q) succeeded", in)
		}
	}
}

func TestDecimal(t *testing.T) {
	cases := []struct {
		m      int64
		digits int
		want   string
	}{
		{0, 2, "0.00"}, {-42500, 2, "-42.50"}, {10, 2, "0.01"}, {-5, 2, "-0.005"},
		{1234567, 2, "1234.567"}, {5000, 0, "5"}, {5500, 0, "5.5"}, {1234, 3, "1.234"},
	}
	for _, c := range cases {
		if got := Decimal(c.m, c.digits); got != c.want {
			t.Errorf("Decimal(%d, %d) = %q; want %q", c.m, c.digits, got, c.want)
		}
	}
}

func TestFormat(t *testing.T) {
	usd := Format{DecimalDigits: 2, DecimalSeparator: ".", GroupSeparator: ",", Symbol: "$", SymbolFirst: true, DisplaySymbol: true}
	eur := Format{DecimalDigits: 2, DecimalSeparator: ",", GroupSeparator: ".", Symbol: "€", DisplaySymbol: true}
	cases := []struct {
		f    Format
		m    int64
		want string
	}{
		{usd, -1234567890, "-$1,234,567.89"}, {usd, 999000, "$999.00"}, {usd, 1000000, "$1,000.00"},
		{eur, 1234500, "1.234,50€"}, {Default, 1234500, "1,234.50"},
	}
	for _, c := range cases {
		if got := c.f.String(c.m); got != c.want {
			t.Errorf("String(%d) = %q; want %q", c.m, got, c.want)
		}
	}
}
