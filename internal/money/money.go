// Package money converts between text and YNAB milliunits (1000 = one unit of
// currency) without ever using floating point.
package money

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Format describes how a plan displays its currency.
type Format struct {
	ISOCode          string `json:"iso_code"`
	DecimalDigits    int    `json:"decimal_digits"`
	DecimalSeparator string `json:"decimal_separator"`
	SymbolFirst      bool   `json:"symbol_first"`
	GroupSeparator   string `json:"group_separator"`
	Symbol           string `json:"currency_symbol"`
	DisplaySymbol    bool   `json:"display_symbol"`
}

// Default is used when YNAB does not report a plan's currency format.
var Default = Format{DecimalDigits: 2, DecimalSeparator: ".", GroupSeparator: ","}

var amountPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]{1,3})?$`)

// Parse reads a plain, unsigned amount such as 1234.56. Separators and symbols
// are rejected because 1,234 means different amounts in different places.
func Parse(s string, digits int) (int64, error) {
	if !amountPattern.MatchString(s) {
		return 0, fmt.Errorf("invalid amount %q: use plain digits such as 1234.56, without a sign, symbol or thousands separator", s)
	}
	whole, frac, _ := strings.Cut(s, ".")
	if len(frac) > digits {
		return 0, fmt.Errorf("invalid amount %q: this plan's currency has %d decimal places", s, digits)
	}
	m, err := strconv.ParseInt(whole+frac+strings.Repeat("0", 3-len(frac)), 10, 64)
	if err != nil {
		return 0, errors.New("amount is too large")
	}
	return m, nil
}

// ParseSigned is Parse with an optional leading + or -.
func ParseSigned(s string, digits int) (int64, error) {
	unsigned, negative := strings.CutPrefix(s, "-")
	if !negative {
		unsigned = strings.TrimPrefix(s, "+")
	}
	m, err := Parse(unsigned, digits)
	if negative {
		m = -m
	}
	return m, err
}

// split returns the sign, whole digits and decimal digits. It keeps any
// non-zero digit beyond the currency's precision instead of rounding it away.
func split(m int64, digits int) (sign, whole, frac string) {
	s := strconv.FormatInt(m, 10)
	if rest, ok := strings.CutPrefix(s, "-"); ok {
		sign, s = "-", rest
	}
	if len(s) < 4 {
		s = strings.Repeat("0", 4-len(s)) + s
	}
	whole, frac = s[:len(s)-3], s[len(s)-3:]
	for len(frac) > digits && strings.HasSuffix(frac, "0") {
		frac = frac[:len(frac)-1]
	}
	return sign, whole, frac
}

// Decimal renders milliunits as an exact machine-readable decimal, e.g. -42.50.
func Decimal(m int64, digits int) string {
	sign, whole, frac := split(m, digits)
	if frac == "" {
		return sign + whole
	}
	return sign + whole + "." + frac
}

// String renders milliunits the way the plan displays them, e.g. -$1,234.50.
func (f Format) String(m int64) string {
	sign, whole, frac := split(m, f.DecimalDigits)
	var b strings.Builder
	for i, r := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteString(f.GroupSeparator)
		}
		b.WriteRune(r)
	}
	if frac != "" {
		b.WriteString(f.DecimalSeparator + frac)
	}
	switch {
	case !f.DisplaySymbol:
		return sign + b.String()
	case f.SymbolFirst:
		return sign + f.Symbol + b.String()
	default:
		return sign + b.String() + f.Symbol
	}
}
