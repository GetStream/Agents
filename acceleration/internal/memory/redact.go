package memory

import (
	"regexp"
	"slices"
	"sort"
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
	securityCode = regexp.MustCompile(`(?i)\b(cvc2?|cvv2?|cid|security code)((?:\s+code)?(?:\s*(?:is|:|-|=|,))?\s*)\d{3,4}\b`)
	// expiryDate is a month and a year as a card's expiry is written.
	expiryDate = regexp.MustCompile(`\b(?:0?[1-9]|1[0-2])\s?/\s?(?:20\d{2}|\d{2})\b`)
	// expiryWord is a word that says the date beside it is an expiry.
	expiryWord = regexp.MustCompile(`(?i)\bexp(?:iry|ires?|ired|iration)?\b`)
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
	text = redactRuns(text)
	// Expiries go before codes, since a code's placeholder is longer than its digits and would
	// move a date after it out of expiryReach.
	text = redactExpiries(text)
	return securityCode.ReplaceAllString(text, "${1}${2}"+CodeRemoved)
}

// redactRuns replaces the card numbers in each run of digit groups in text, keeping the rest of
// each run as it was written.
func redactRuns(text string) string {
	dates := expiryDate.FindAllStringIndex(text, -1)
	inDate := func(group []int) bool {
		next := sort.Search(len(dates), func(i int) bool { return dates[i][1] > group[0] })
		return next < len(dates) && dates[next][0] < group[1]
	}
	var b strings.Builder
	last := 0
	for _, at := range digitRun.FindAllStringIndex(text, -1) {
		groups := digits.FindAllStringIndex(text[at[0]:at[1]], -1)
		for _, group := range groups {
			group[0], group[1] = group[0]+at[0], group[1]+at[0]
		}
		card := cardGroups(text, groups, inDate)
		for i := 0; i < len(groups); i++ {
			if !card[i] {
				continue
			}
			b.WriteString(text[last:groups[i][0]])
			b.WriteString(CardRemoved)
			for i+1 < len(groups) && card[i+1] {
				i++
			}
			last = groups[i][1]
		}
	}
	b.WriteString(text[last:])
	return b.String()
}

// cardGroups marks the groups of a run that are part of a card number. A run may hold more than
// a card, such as a code said right after it or a number right before it, and a span joining
// part of the card with its neighbour can pass the Luhn check too, so every group of every span
// of whole groups that is a card number is marked.
//
// A first or last group that is part of a date, such as the month of an expiry said right after
// the card, is left out when the cards are found the same without it, so the date stays whole for
// redactExpiries. A card that needs it, such as one whose last digit starts "2/29", keeps it.
func cardGroups(text string, groups [][]int, inDate func([]int) bool) []bool {
	whole := markCards(text, groups, 0, len(groups))
	lo, hi := 0, len(groups)
	if inDate(groups[0]) {
		lo++
	}
	if hi > lo && inDate(groups[hi-1]) {
		hi--
	}
	if lo == 0 && hi == len(groups) {
		return whole
	}
	without := markCards(text, groups, lo, hi)
	if slices.Equal(whole[lo:hi], without[lo:hi]) {
		return without
	}
	return whole
}

// markCards marks the groups in groups[lo:hi] that are part of a span of 13 to 19 digits that
// passes the Luhn check.
func markCards(text string, groups [][]int, lo, hi int) []bool {
	card := make([]bool, len(groups))
	var number []byte
	for start := lo; start < hi; start++ {
		number = number[:0]
		for end := start; end < hi; end++ {
			number = append(number, text[groups[end][0]:groups[end][1]]...)
			if len(number) > 19 {
				break
			}
			if len(number) >= 13 && luhn(number) {
				for in := start; in <= end; in++ {
					card[in] = true
				}
			}
		}
	}
	return card
}

// luhn reports whether digits pass the Luhn check every card number carries.
func luhn(digits []byte) bool {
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
	anchors := expiryAnchors(text)
	var b strings.Builder
	last := 0
	for _, at := range expiryDate.FindAllStringIndex(text, -1) {
		from, to := at[0]-expiryReach, at[1]+expiryReach
		next := sort.Search(len(anchors), func(i int) bool { return anchors[i][1] > from })
		if next == len(anchors) || anchors[next][0] >= to {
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

// expiryAnchors are where text holds a removed card number or an expiry word, in order. The word
// inside an expiry's own placeholder is not one, so text redacted again loses no other date.
func expiryAnchors(text string) [][]int {
	anchors := cardRemoved.FindAllStringIndex(text, -1)
	for _, at := range expiryWord.FindAllStringIndex(text, -1) {
		if at[0] > 0 && strings.HasPrefix(text[at[0]-1:], ExpiryRemoved) {
			continue
		}
		anchors = append(anchors, at)
	}
	slices.SortFunc(anchors, func(a, b []int) int { return a[0] - b[0] })
	return anchors
}
