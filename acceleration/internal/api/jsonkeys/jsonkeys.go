// Package jsonkeys finds a key that a JSON object filling a struct sends twice, compared the way encoding/json matches
// a key to a struct field.
package jsonkeys

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"sync"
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

// Check returns a *RepeatedKeyError for the first key, at any depth, that equals an earlier key of an object
// encoding/json decodes into a struct, ignoring case, and nil when there is none. encoding/json fills a struct field
// from every key that matches it this way and keeps the last one, while a schema check reads only the key spelled as
// in the schema, so the two could read different values. encoding/json keeps every key of a map or an any, and a
// type with its own UnmarshalJSON reads its keys itself, so the keys of such an object are not checked. into is what
// data was decoded into, such as a pointer to the request, and root is the location of the whole document, such as
// "body".
//
// data must be JSON that encoding/json has already decoded into into, since its depth limit then bounds the walk.
// Check returns nil for anything else.
func Check(data []byte, root string, into any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber() // a number is skipped, so it is not worth parsing
	path := []string{root}
	// An error is text that is not JSON, which encoding/json refuses before anyone asks Check about it.
	if repeated, _ := walk(decoder, &path, reflect.TypeOf(into)); repeated != nil {
		return repeated
	}
	return nil
}

// walk reads one value from decoder, which encoding/json decodes into a value of type target. path holds the location
// of that value, one entry per step. A token that does not read stops the walk with its error, since More can keep
// offering an array element that is not there.
func walk(decoder *json.Decoder, path *[]string, target reflect.Type) (*RepeatedKeyError, error) {
	target = container(target)
	if target == nil {
		var skipped json.RawMessage
		return nil, decoder.Decode(&skipped)
	}
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		var fields *structFields
		var elem reflect.Type
		switch target.Kind() {
		case reflect.Struct:
			fields = fieldsOf(target)
		case reflect.Map:
			elem = target.Elem()
		}
		seen := map[string]string{}
		for decoder.More() {
			token, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key, _ := token.(string)
			*path = append(*path, "."+key)
			valueType := elem
			if fields != nil {
				folded := fold(key)
				if earlier, ok := seen[folded]; ok {
					return &RepeatedKeyError{Location: strings.Join(*path, ""), Earlier: earlier}, nil
				}
				seen[folded] = key
				valueType = fields.of(key, folded)
			}
			if repeated, err := walk(decoder, path, valueType); repeated != nil || err != nil {
				return repeated, err
			}
			*path = (*path)[:len(*path)-1]
		}
	case json.Delim('['):
		var elem reflect.Type
		if kind := target.Kind(); kind == reflect.Slice || kind == reflect.Array {
			elem = target.Elem()
		}
		for index := 0; decoder.More(); index++ {
			*path = append(*path, "["+strconv.Itoa(index)+"]")
			if repeated, err := walk(decoder, path, elem); repeated != nil || err != nil {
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

var unmarshalerType = reflect.TypeFor[json.Unmarshaler]()

// container is the struct, map, slice or array type that encoding/json decodes a value of type t into, through any
// pointers. It is nil when no struct is filled from the keys under the value: a scalar, an any, or a type that
// decodes itself with UnmarshalJSON (json.RawMessage).
func container(t reflect.Type) reflect.Type {
	for t != nil {
		if t.Implements(unmarshalerType) || reflect.PointerTo(t).Implements(unmarshalerType) {
			return nil
		}
		switch t.Kind() {
		case reflect.Pointer:
			t = t.Elem()
		case reflect.Struct, reflect.Map, reflect.Slice, reflect.Array:
			return t
		default:
			return nil
		}
	}
	return nil
}

// structFields are the types of a struct's fields, by the key encoding/json fills each from.
type structFields struct {
	exact  map[string]reflect.Type
	folded map[string]reflect.Type
}

// of is the type of the field a key fills: the field named exactly so, else the first whose name equals it ignoring
// case, as encoding/json picks. It is nil for a key that fills no field.
func (f *structFields) of(key, folded string) reflect.Type {
	if t, ok := f.exact[key]; ok {
		return t
	}
	return f.folded[folded]
}

// fieldsByType holds the structFields of each struct type, so a body pays for reflection once per type.
var fieldsByType sync.Map

// fieldsOf reads a struct's fields with encoding/json's rules: exported fields under their json tag name or Go name,
// none tagged "-", and the fields of an untagged embedded struct promoted into it. Of two fields with one name, the
// shallower one wins, then the tagged one, and with no winner the key fills neither. reflect.VisibleFields cannot do
// this: it hides fields by their Go name, where encoding/json goes by the json name.
func fieldsOf(t reflect.Type) *structFields {
	if cached, ok := fieldsByType.Load(t); ok {
		return cached.(*structFields)
	}
	type candidate struct {
		t      reflect.Type
		depth  int
		tagged bool
		tied   bool
	}
	var names []string
	byName := map[string]*candidate{}
	// A struct embedded again deeper down adds nothing, and an embedded pointer to itself would never end, so each
	// struct type is read at the shallowest depth it is at. Two at one depth are both read, so their fields tie.
	read := map[reflect.Type]bool{}
	for depth, level := 0, []reflect.Type{t}; len(level) > 0; depth++ {
		var next []reflect.Type
		for _, structType := range level {
			if read[structType] {
				continue
			}
			for field := range structType.Fields() {
				if embedded := promotes(field); embedded != nil {
					next = append(next, embedded)
					continue
				}
				name, tagged, ok := jsonName(field)
				if !ok {
					continue
				}
				best, seen := byName[name]
				switch {
				case !seen:
					names = append(names, name)
					byName[name] = &candidate{t: field.Type, depth: depth, tagged: tagged}
				case depth > best.depth || best.tagged && !tagged:
				case !best.tagged && tagged:
					*best = candidate{t: field.Type, depth: depth, tagged: true}
				default:
					best.tied = true
				}
			}
		}
		for _, structType := range level {
			read[structType] = true
		}
		level = next
	}
	fields := &structFields{exact: map[string]reflect.Type{}, folded: map[string]reflect.Type{}}
	for _, name := range names {
		if best := byName[name]; !best.tied {
			fields.exact[name] = best.t
			if _, ok := fields.folded[fold(name)]; !ok {
				fields.folded[fold(name)] = best.t
			}
		}
	}
	cached, _ := fieldsByType.LoadOrStore(t, fields)
	return cached.(*structFields)
}

// jsonName is the key encoding/json fills field from, whether its tag gives it, and false for a field it skips.
func jsonName(field reflect.StructField) (name string, tagged, ok bool) {
	tag := field.Tag.Get("json")
	if tag == "-" || !field.IsExported() {
		return "", false, false
	}
	name, _, _ = strings.Cut(tag, ",")
	if name != "" {
		return name, true, true
	}
	return field.Name, false, true
}

// promotes is the struct type of field when it is an untagged embedded struct, whose own fields encoding/json reads
// as the outer struct's, and nil otherwise.
func promotes(field reflect.StructField) reflect.Type {
	t := field.Type
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	tag := field.Tag.Get("json")
	if name, _, _ := strings.Cut(tag, ","); !field.Anonymous || t.Kind() != reflect.Struct || name != "" || tag == "-" {
		return nil
	}
	return t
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
