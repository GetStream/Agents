# internal/api/jsonkeys

`Check` finds the first key of a JSON object that fills the same struct field as an earlier key of that object. It
matches a key to a field as encoding/json does: the field named exactly as the key, else the first field whose name
equals the key under Unicode simple case folding (as `strings.EqualFold`). Huma checks a body against the schema by
the key spelled as in the schema, and encoding/json then fills the field from the last key that matches it, so a body
with such a repeat is refused before either reads it. A key that fills no field is not checked.

`Check` follows the Go type the document was decoded into. It checks the keys of each object that fills a struct,
a struct in a map value or a list included. It does not check the keys of an object that fills a map, an `any` or a
type with its own `UnmarshalJSON` (`json.RawMessage`): encoding/json keeps every key of a map or an `any`, and such a
type reads its keys itself.

Callers: the JSON format of the router's Huma API (`jsonFormat` in `internal/api/openapi.go`) and the session socket's
start frame (`decodeSocketSession` in `internal/api/session_create.go`). Both answer a 400 `validation_failed`.

Run `Check` only on JSON that encoding/json has already decoded: its depth limit bounds the walk.
