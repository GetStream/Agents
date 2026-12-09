// Package providerfailure marks a failure that a speech provider caused: the provider sent an
// error, closed or dropped its connection, or sent audio that the router could not decode. An
// STT or a TTS adapter wraps such a failure with Wrap. A failure of the router itself stays
// unwrapped, so that a caller gets internal_error for it and model_failed only for the provider.
package providerfailure

// Error is a failure that a provider caused.
type Error struct {
	Err error
}

func (e *Error) Error() string { return e.Err.Error() }

func (e *Error) Unwrap() error { return e.Err }

// Wrap returns err as a failure of its provider. It returns nil for nil.
func Wrap(err error) error {
	if err == nil {
		return nil
	}
	return &Error{Err: err}
}
