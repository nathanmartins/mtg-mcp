package prices

import (
	"math"
	"strconv"
)

// Money is an amount in cents of the currency of one marketplace. Whole cents keep sums exact.
// Amounts of different marketplaces are never added up or converted.
type Money int64

const centsPerUnit = 100

// NewMoney rounds an amount to cents.
func NewMoney(amount float64) Money {
	return Money(math.Round(amount * centsPerUnit))
}

// Parse reads a price as Scryfall gives it. It returns false if there is none.
func Parse(text string) (Money, bool) {
	amount, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(amount) || math.IsInf(amount, 0) {
		return 0, false
	}
	price := NewMoney(amount)
	return price, price > 0
}
