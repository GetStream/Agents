package serverside

import (
	"context"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/apierr"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
)

type untaggedReq struct {
	Name   string
	Custom *map[string]any
}

type nestedTagged struct {
	Hidden *int `json:"hidden,omitempty" serverside:"true"`
}

type taggedReq struct {
	Title  *string                 `json:"title,omitempty"`
	Custom *map[string]any         `json:"custom,omitempty"`
	Secret *string                 `json:"secret,omitempty" serverside:"true"`
	Nested *nestedTagged           `json:"nested,omitempty"`
	Items  []nestedTagged          `json:"items,omitempty"`
	ByKey  map[string]nestedTagged `json:"by_key,omitempty"`
}

func TestRefuseSkipsServerSideNilAndUntaggedTypes(t *testing.T) {
	backend := reqctx.WithServerSide(context.Background(), true)
	secret := "x"

	_, refused := Refuse(backend, &taggedReq{Secret: &secret})
	require.False(t, refused)

	_, refused = Refuse(context.Background(), nil)
	require.False(t, refused)

	_, refused = Refuse(context.Background(), &untaggedReq{
		Name:   "hello",
		Custom: &map[string]any{"nested": map[string]any{"secret": "ok"}},
	})
	require.False(t, refused)
	require.False(t, hasTaggedFields(reflect.TypeFor[untaggedReq]()))
}

func TestRefuseFindsNestedTaggedFieldsAndSkipsArbitraryCustomMaps(t *testing.T) {
	zero := 0
	secret := "x"
	req := &taggedReq{
		Custom: &map[string]any{"a": 1, "b": map[string]any{"c": 2}},
		Secret: &secret,
		Nested: &nestedTagged{Hidden: &zero},
		Items:  []nestedTagged{{}, {Hidden: &zero}},
		ByKey:  map[string]nestedTagged{"z": {Hidden: &zero}, "a": {Hidden: &zero}},
	}

	failure, refused := Refuse(context.Background(), req)
	require.True(t, refused)
	require.Equal(t, apierr.CodeServerSideOnly, failure.Code)
	require.Equal(t,
		"field secret can only be sent using server-side authentication; "+
			"field nested.hidden can only be sent using server-side authentication; "+
			"field items[1].hidden can only be sent using server-side authentication; "+
			"field by_key[a].hidden can only be sent using server-side authentication; "+
			"field by_key[z].hidden can only be sent using server-side authentication",
		failure.Message,
	)

	// Allowed fields and arbitrary custom maps alone are never refused.
	title := "hello"
	_, refused = Refuse(context.Background(), &taggedReq{
		Title:  &title,
		Custom: &map[string]any{"secret": "not a serverside struct field"},
	})
	require.False(t, refused)
}
