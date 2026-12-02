package routes

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEveryGroupMountsEachRouteOnceInOrder(t *testing.T) {
	for name, mountGroup := range map[string]func(Mount, ...Route){
		"router API": MountRouterAPI, "peers": MountPeers, "webhooks": MountWebhooks, "consent": MountConsent,
	} {
		t.Run(name, func(t *testing.T) {
			var mounted []string
			mount := func(pattern, name string, _ http.HandlerFunc) { mounted = append(mounted, pattern+" "+name) }

			mountGroup(mount, Route{Pattern: "GET /a", Name: "A"}, Route{Pattern: "POST /b", Name: "B"})

			require.Equal(t, []string{"GET /a A", "POST /b B"}, mounted)
		})
	}
}
