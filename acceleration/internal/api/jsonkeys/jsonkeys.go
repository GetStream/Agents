// Package jsonkeys finds a key that a JSON object sends twice, compared the way encoding/json matches a key to a
// struct field.
package jsonkeys

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"github.com/GetStream/Vision-Agents/acceleration/internal/quote"
)

// RepeatedKeyError is a key of an object that equals an earlier key of the same object, ignoring case.
type RepeatedKeyError struct {
	// Location is where the key is, written as Huma writes a field's location: body.memory.ENABLED.
	Location string
	// Earlier is the key it repeats, as the object sent it first: enabled.
	Earlier string
}

func (e *RepeatedKeyError) Error() string {
	return fmt.Sprintf("%s repeats the key %q: send each key once", quote.Value(e.Location), quote.Value(e.Earlier))
}

// Check returns a *RepeatedKeyError for the first key, at any depth, that equals an earlier key of its own object
// ignoring case, and nil when there is none. encoding/json fills a struct field from every key that matches it this
// way and keeps the last one, while a schema check reads only the key spelled as in the schema, so the two could read
// different values. root is the location of the whole document, such as "body".
//
// data must be JSON that encoding/json has already decoded, since its depth limit then bounds the walk. Check
// returns nil for anything else.
func Check(data []byte, root string) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber() // a number is skipped, so it is not worth parsing
	path := []string{root}
	// An error is text that is not JSON, which encoding/json refuses before anyone asks Check about it.
	if repeated, _ := walk(decoder, &path); repeated != nil {
		return repeated
	}
	return nil
}

// walk reads one value from decoder. path holds the location of that value, one entry per step. A token that does
// not read stops the walk with its error, since More can keep offering an array element that is not there.
func walk(decoder *json.Decoder, path *[]string) (*RepeatedKeyError, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		seen := map[string]string{}
		for decoder.More() {
			token, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key, _ := token.(string)
			*path = append(*path, "."+key)
			folded := fold(key)
			if earlier, ok := seen[folded]; ok {
				return &RepeatedKeyError{Location: strings.Join(*path, ""), Earlier: earlier}, nil
			}
			seen[folded] = key
			if repeated, err := walk(decoder, path); repeated != nil || err != nil {
				return repeated, err
			}
			*path = (*path)[:len(*path)-1]
		}
	case json.Delim('['):
		for index := 0; decoder.More(); index++ {
			*path = append(*path, "["+strconv.Itoa(index)+"]")
			if repeated, err := walk(decoder, path); repeated != nil || err != nil {
				return repeated, err
			}
			*path = (*path)[:len(*path)-1]
		}
	default:
		return nil, nil
	}
	_, err = decoder.Token() // the closing } or ]
	return nil, err
}

// fold gives every key that strings.EqualFold holds equal the same text, so a map finds the earlier one: each rune
// becomes the smallest rune of its Unicode simple folding orbit. "Kind" with a Kelvin sign and "kind" both fold to
// "KIND", as encoding/json matches them both to a field named kind.
func fold(key string) string {
	var folded strings.Builder
	folded.Grow(len(key))
	for _, r := range key {
		smallest := r
		for other := unicode.SimpleFold(r); other != r; other = unicode.SimpleFold(other) {
			smallest = min(smallest, other)
		}
		folded.WriteRune(smallest)
	}
	return folded.String()
}
