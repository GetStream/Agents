package phone

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/nyaruka/phonenumbers"

	"github.com/GetStream/Vision-Agents/acceleration/internal/phone/region"
	"github.com/GetStream/Vision-Agents/acceleration/internal/quote"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stack"
)

// National is a number's digits after its country code, as a vendor's search takes them, or
// empty when it cannot be parsed.
func National(e164 string) string {
	parsed, err := phonenumbers.Parse(strings.TrimSpace(e164), "")
	if err != nil {
		return ""
	}
	return phonenumbers.GetNationalSignificantNumber(parsed)
}

// Country is the ISO 3166-1 alpha-2 region a number is in, which is what the price of a text
// or a minute to it depends on (region.Of).
func Country(e164 string) string {
	return region.Of(e164)
}

// soldIn are the countries numbers are sold in. A number elsewhere waits on documents and a
// carrier's review before it works, while a bought number is taken to work at once.
var soldIn = []string{"US", "CA"}

// sold refuses a country numbers are not sold in, before any vendor is asked.
func sold(country string) error {
	if slices.Contains(soldIn, strings.ToUpper(country)) {
		return nil
	}
	if country == "" {
		return stack.Wrap(Invalid(errors.New("numbers outside the US and Canada are not for sale")))
	}
	return stack.Wrap(Invalid(fmt.Errorf("numbers in the country %q are not for sale: use %q or %q",
		quote.Value(country), soldIn[0], soldIn[1])))
}

// calledIn are the countries the deployment's vendor accounts call. Each account refuses a call
// elsewhere only after the router accepted it. It is kept apart from soldIn because what an
// account may call and where numbers are sold are each widened on their own.
var calledIn = []string{"US", "CA"}

// called refuses a call to a country the deployment's vendor accounts do not call, before any
// vendor is asked. A customer's own SIP trunk calls where its carrier lets it. A number in no
// known country goes on: one in an area code newer than the phone library would be refused.
func called(vendor, to string) error {
	country := Country(to)
	if vendor == SIPTrunkVendor || country == "" || slices.Contains(calledIn, country) {
		return nil
	}
	return stack.Wrap(notDialable{marked{fmt.Errorf("to must be a number in %q or %q, not in %q",
		calledIn[0], calledIn[1], country), ErrDestinationRefused}})
}
