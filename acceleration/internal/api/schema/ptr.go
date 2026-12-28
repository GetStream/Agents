package schema

// Value reads an optional field, which the generated types carry as pointers.
func Value[T any](pointer *T) T {
	if pointer == nil {
		var zero T
		return zero
	}
	return *pointer
}

// Override prefers what the request said over what the config did. An omitted field is
// the config's to decide, which is the whole point of naming one.
func Override[T any](base T, requested *T) T {
	if requested == nil {
		return base
	}
	return *requested
}

// Optional carries a string only when there is one, which is how an unset field stays
// unset on the way back out.
func Optional(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}
