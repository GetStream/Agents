package authit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

// maxBody is as much of an answer as a step reads.
const maxBody = 1 << 20

// Runner runs a plan's steps against env.
type Runner struct {
	Env    Env
	HTTP   *http.Client
	Dialer *websocket.Dialer
}

// NewRunner is a Runner with clients that give up after timeout.
func NewRunner(env Env, timeout time.Duration) Runner {
	return Runner{
		Env:    env,
		HTTP:   &http.Client{Timeout: timeout},
		Dialer: &websocket.Dialer{HandshakeTimeout: timeout},
	}
}

// answer is what a step got back.
type answer struct {
	status int
	header http.Header
	fields map[string]any
}

// Run runs steps in order and returns the first that did not go as expected. A failure
// names the step and the status, and the error code and message of the answer, never a
// token or a secret.
func (r Runner) Run(ctx context.Context, steps []Step) error {
	captured := map[string]string{}
	for i, step := range steps {
		times := max(step.Repeat, 1)
		for n := range times {
			got, err := r.do(ctx, step, captured)
			if err != nil {
				return fmt.Errorf("step %d (%s %s as %s): %w", i+1, step.Method, step.Path, step.As, err)
			}
			if err := check(step, got, captured); err != nil {
				attempt := ""
				if times > 1 {
					attempt = fmt.Sprintf(", attempt %d of %d", n+1, times)
				}
				return fmt.Errorf("step %d (%s %s as %s%s): %w", i+1, step.Method, step.Path, step.As, attempt, err)
			}
			for name, field := range step.Capture {
				value, ok := got.fields[field].(string)
				if !ok || value == "" {
					return fmt.Errorf("step %d (%s %s): no %q to capture as %s", i+1, step.Method, step.Path, field, name)
				}
				captured[name] = value
			}
		}
	}
	return nil
}

func (r Runner) do(ctx context.Context, step Step, captured map[string]string) (answer, error) {
	request, err := buildRequest(r.Env, step, captured)
	if err != nil {
		return answer{}, err
	}
	request = request.WithContext(ctx)
	if step.Transport == "ws" {
		conn, response, err := r.Dialer.DialContext(ctx, request.URL.String(), request.Header)
		if conn != nil {
			_ = conn.Close()
		}
		if response == nil {
			return answer{}, fmt.Errorf("no handshake answer: %w", err)
		}
		defer response.Body.Close()
		return read(response)
	}
	response, err := r.HTTP.Do(request)
	if err != nil {
		return answer{}, err
	}
	defer response.Body.Close()
	return read(response)
}

func read(response *http.Response) (answer, error) {
	got := answer{status: response.StatusCode, header: response.Header}
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxBody))
	if err != nil && !errors.Is(err, io.EOF) {
		return got, err
	}
	// An answer that is not a JSON object leaves nothing to capture; the status still counts.
	_ = json.Unmarshal(raw, &got.fields)
	return got, nil
}

// check compares an answer with what step expects of it.
func check(step Step, got answer, captured map[string]string) error {
	if !step.Expect.Admits(got.status) {
		return fmt.Errorf("answered %d%s, want %s", got.status, describe(got.fields), step.Expect)
	}
	if step.Header != "" && got.header.Get(step.Header) == "" {
		return fmt.Errorf("answered %d without %s", got.status, step.Header)
	}
	for field, name := range step.Same {
		if fmt.Sprint(got.fields[field]) != captured[name] {
			return fmt.Errorf("%s changed, want the %s captured before", field, name)
		}
	}
	for field, name := range step.Differs {
		if fmt.Sprint(got.fields[field]) == captured[name] {
			return fmt.Errorf("%s is still the %s captured before", field, name)
		}
	}
	for field, value := range step.DiffersLiteral {
		if fmt.Sprint(got.fields[field]) == value {
			return fmt.Errorf("%s is %q, want any other", field, value)
		}
	}
	return nil
}

// describe is an error answer's code and message: the parts that say why, and never a token.
// The router answers {"error": {...}}, the gateway {"code", "message"} in chat's envelope.
func describe(fields map[string]any) string {
	if fields == nil {
		return ""
	}
	inner, _ := fields["error"].(map[string]any)
	if inner == nil {
		inner = fields
	}
	code, message := inner["code"], inner["message"]
	if code == nil && message == nil {
		return ""
	}
	return fmt.Sprintf(" (%v: %v)", code, message)
}
