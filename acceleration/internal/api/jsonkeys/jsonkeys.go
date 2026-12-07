// Package jsonkeys finds two keys of a JSON object that fill the same struct field, matched to the field the way
// encoding/json matches them.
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

// RepeatedKeyError says that a key of an object fills the same struct field as an earlier key of that object.
type RepeatedKeyError struct {
	// Location is where the key is, written as Huma writes a field's location: body.memory.ENABLED.
	Location string
	// Earlier is the key it repeats, as the object sent it first: enabled.
	Earlier string
}

func (e *RepeatedKeyError) Error() string {
	return fmt.Sprintf("%s repeats the key %q: send each key once", quote.Value(e.Location), quote.Value(e.Earlier))
}

// Check returns a *RepeatedKeyError for the first key, at any depth, that fills the same struct field as an earlier
// key of its object, and nil when there is none. encoding/json fills a field from every key equal to its name
// ignoring case and keeps the last value, while the schema check reads only the key spelled as in the schema, so the
// two would read different values. A key that fills no field is not checked. The keys of a map or an any are not
// checked either, because encoding/json keeps every one of them. A type with its own UnmarshalJSON reads its keys
// itself, so its keys are not checked. into is what data was decoded into, such as a pointer to the request. root
// is the location of the whole document, such as "body".
//
// data must be JSON that encoding/json has already decoded into into, because its depth limit then bounds the walk.
// Check returns nil for anything else.
func Check(data []byte, root string, into any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber() // keeps numbers as text, since Check never reads their values
	path := []string{root}
	// The error only says that data is not JSON, and encoding/json refuses such data before Check runs.
	if repeated, _ := walk(decoder, &path, reflect.TypeOf(into)); repeated != nil {
		return repeated
	}
	return nil
}

// walk reads one value from decoder, where encoding/json decodes that value into target. path holds the location of
// that value, one entry per step. walk returns the first repeated key it finds, or the first error from reading. It
// stops on that error because decoder.More can keep returning true on text that does not read, and the loop would
// never end.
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
		seen := map[string]string{} // the first key that filled each field, by the field's name
		for decoder.More() {
			token, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			key, _ := token.(string)
			*path = append(*path, "."+key)
			valueType := elem
			if fields != nil {
				name, fieldType, fills := fields.of(key)
				if fills {
					if earlier, ok := seen[name]; ok {
						return &RepeatedKeyError{Location: strings.Join(*path, ""), Earlier: earlier}, nil
					}
					seen[name] = key
				}
				valueType = fieldType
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
	_, err = decoder.Token() // read the closing } or ]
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

// structFields are the fields of a struct, by the name encoding/json fills each from.
type structFields struct {
	// exact holds the type of each field by its name.
	exact map[string]reflect.Type
	// folded holds the name of the first field for each folded name.
	folded map[string]string
}

// of returns the name and type of the field a key fills: the field named exactly as the key, else the first field
// whose name equals the key ignoring case, as encoding/json picks. fills is false for a key that fills no field.
func (f *structFields) of(key string) (name string, t reflect.Type, fills bool) {
	if t, ok := f.exact[key]; ok {
		return key, t, true
	}
	name, fills = f.folded[fold(key)]
	return name, f.exact[name], fills
}

// fieldsByType holds the structFields of each struct type, so a body pays for reflection once per type.
var fieldsByType sync.Map

// fieldsOf reads a struct's fields by encoding/json's rules. A field counts when it is exported and not tagged "-".
// Its name is the json tag name, or the Go name when the tag has none. The fields of an embedded struct with no json
// name count as the outer struct's. When two fields have one name, the shallower one wins. At the same depth the
// tagged one wins. If neither wins, a key fills neither field. reflect.VisibleFields cannot do this, because it hides
// fields by Go name and encoding/json goes by json name.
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
	// Each struct type is read once, at the shallowest depth where it appears. That stops a struct embedded again deeper
	// down, or an embedded pointer to itself, from looping. Two structs at one depth are both read, so their fields
	// with one name tie.
	read := map[reflect.Type]bool{}
	for depth, level := 0, []reflect.Type{t}; len(level) > 0; depth++ {
		var next []reflect.Type
		for _, structType := range level {
			if read[structType] {
				continue
			}
			for field := range structType.Fields() {
				tag := field.Tag.Get("json")
				if embedded := promotes(field, tag); embedded != nil {
					next = append(next, embedded)
					continue
				}
				name, tagged, ok := jsonName(field, tag)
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
	fields := &structFields{exact: map[string]reflect.Type{}, folded: map[string]string{}}
	for _, name := range names {
		if best := byName[name]; !best.tied {
			fields.exact[name] = best.t
			if _, ok := fields.folded[fold(name)]; !ok {
				fields.folded[fold(name)] = name
			}
		}
	}
	cached, _ := fieldsByType.LoadOrStore(t, fields)
	return cached.(*structFields)
}

// jsonName returns the name encoding/json fills field from, given the field's json tag, and whether that name comes
// from the tag. ok is false for a field encoding/json skips.
func jsonName(field reflect.StructField, tag string) (name string, tagged, ok bool) {
	if tag == "-" || !field.IsExported() {
		return "", false, false
	}
	name, _, _ = strings.Cut(tag, ",")
	if name != "" {
		return name, true, true
	}
	return field.Name, false, true
}

// promotes is the struct type of field when it is an embedded struct with no json name in tag, whose own fields
// encoding/json reads as the outer struct's, and nil otherwise.
func promotes(field reflect.StructField, tag string) reflect.Type {
	t := field.Type
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if name, _, _ := strings.Cut(tag, ","); !field.Anonymous || t.Kind() != reflect.Struct || name != "" {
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
