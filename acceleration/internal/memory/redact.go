package memory

import (
	"regexp"
	"strings"
)

// The placeholders that stand where payment card data was.
const (
	CardRemoved   = "[card number removed]"
	CodeRemoved   = "[code removed]"
	ExpiryRemoved = "[expiry removed]"
)

var (
	// digitRun is digits in groups joined by single spaces or dashes, as a card number is written.
	digitRun = regexp.MustCompile(`\d+(?:[ -]\d+)*`)
	// digits is one group of a run.
	digits = regexp.MustCompile(`\d+`)
	// securityCode is a card's security code after the word for it, which is kept.
	securityCode = regexp.MustCompile(`(?i)\b(cvc2?|cvv2?|cid|security code)((?:\s+code)?(?:\s*(?:is|:|-|=))?\s*)\d{3,4}\b`)
	// expiryDate is a month and a year as a card's expiry is written.
	expiryDate = regexp.MustCompile(`\b(?:0?[1-9]|1[0-2])\s?/\s?(?:\d{4}|\d{2})\b`)
	// expiryWord is a word that says the date beside it is an expiry.
	expiryWord = regexp.MustCompile(`(?i)\bexp(?:iry|ires|iration)?\b`)
	// cardRemoved is the placeholder a card number was replaced with.
	cardRemoved = regexp.MustCompile(regexp.QuoteMeta(CardRemoved))
)

// expiryReach is how far, in bytes, a date may sit from a card number or an expiry word to be
// taken for the card's expiry, so a date said elsewhere in the same message stays as it is.
const expiryReach = 24

// Redact takes payment card data out of text written to a memory store. A memory is recalled
// into later conversations and kept long after the call, so a card number, its security code
// and its expiry are never written to one, whatever the person asked.
//
// A card number is 13 to 19 digits that pass the Luhn check, which keeps order and phone
// numbers as they are. An expiry is a month and year only near a card number or an expiry
// word, so other dates stay.
func Redact(text string) string {
	text = digitRun.ReplaceAllStringFunc(text, redactCards)
	// Expiries go before codes, since a code's placeholder is longer than its digits and would
	// move a date after it out of expiryReach.
	text = redactExpiries(text)
	return securityCode.ReplaceAllString(text, "${1}${2}"+CodeRemoved)
}

// redactCards replaces the card numbers in a run of digit groups, keeping the rest of the run as
// it was written.
func redactCards(run string) string {
	groups := digits.FindAllStringIndex(run, -1)
	cards := cardsIn(run, groups, 0, len(groups))
	if len(cards) == 0 {
		return run
	}
	var b strings.Builder
	last := 0
	for _, card := range cards {
		b.WriteString(run[last:groups[card[0]][0]])
		b.WriteString(CardRemoved)
		last = groups[card[1]][1]
	}
	b.WriteString(run[last:])
	return b.String()
}

// cardsIn is the first and last group of each card number in groups[lo:hi], in order. The run
// may hold more than a card, such as a code said right after it or a number right before it, so
// the span of whole groups with the most digits that is a card is taken first, then the groups on
// either side of it are searched the same way.
func cardsIn(run string, groups [][]int, lo, hi int) [][2]int {
	best, digitsOfBest := [2]int{-1, -1}, 0
	for start := lo; start < hi; start++ {
		var number []byte
		for end := start; end < hi; end++ {
			number = append(number, run[groups[end][0]:groups[end][1]]...)
			if len(number) > 19 {
				break
			}
			if len(number) >= 13 && len(number) > digitsOfBest && luhn(string(number)) {
				best, digitsOfBest = [2]int{start, end}, len(number)
			}
		}
	}
	if best[0] < 0 {
		return nil
	}
	cards := append(cardsIn(run, groups, lo, best[0]), best)
	return append(cards, cardsIn(run, groups, best[1]+1, hi)...)
}

// luhn reports whether digits pass the Luhn check every card number carries.
func luhn(digits string) bool {
	sum := 0
	double := false
	for i := len(digits) - 1; i >= 0; i-- {
		d := int(digits[i] - '0')
		if double {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}

// redactExpiries replaces the dates that sit near a removed card number or an expiry word.
func redactExpiries(text string) string {
	var b strings.Builder
	last := 0
	for _, at := range expiryDate.FindAllStringIndex(text, -1) {
		if !nearCard(text, at[0], at[1]) {
			continue
		}
		b.WriteString(text[last:at[0]])
		b.WriteString(ExpiryRemoved)
		last = at[1]
	}
	if last == 0 {
		return text
	}
	b.WriteString(text[last:])
	return b.String()
}

// nearCard reports whether a card number was removed, or an expiry word said, within
// expiryReach of text[from:to].
func nearCard(text string, from, to int) bool {
	from, to = from-expiryReach, to+expiryReach
	for _, words := range [][][]int{cardRemoved.FindAllStringIndex(text, -1), expiryWord.FindAllStringIndex(text, -1)} {
		for _, at := range words {
			if at[0] < to && at[1] > from {
				return true
			}
		}
	}
	return false
}
