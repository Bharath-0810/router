package openaicompat_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"weave-os/router/internal/providers"
	"weave-os/router/internal/providers/openaicompat"
	"weave-os/router/internal/router"
)

func TestProxy_GatewayMemoTracksWorkingPathPerEndpoint(t *testing.T) {
	for _, tc := range []struct {
		name       string
		routeMoves bool
	}{
		{name: "mixed chat and responses paths"},
		{name: "working route changes", routeMoves: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			chatPath := "/gateway/v1/chat/completions"
			const responsesPath = "/gateway/responses"
			var seen []string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				seen = append(seen, r.URL.Path)
				valid := r.URL.Path == chatPath || r.URL.Path == responsesPath
				mu.Unlock()
				w.Header().Set("Content-Type", "application/json")
				if !valid {
					w.WriteHeader(http.StatusNotFound)
					_, _ = io.WriteString(w, `{"error":{"message":"route not found"}}`)
					return
				}
				_, _ = io.WriteString(w, `{"id":"synthetic"}`)
			}))
			defer srv.Close()
			client := openaicompat.NewGatewayClient("synthetic", srv.URL+"/gateway")
			call := func(endpoint providers.Endpoint) []string {
				t.Helper()
				req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/synthetic", nil)
				rec := httptest.NewRecorder()
				err := client.Proxy(t.Context(), router.Decision{Model: "synthetic"}, providers.PreparedRequest{Body: []byte(`{"model":"synthetic"}`), Endpoint: endpoint}, rec, req)
				require.NoError(t, err)
				require.Contains(t, rec.Body.String(), "synthetic")
				mu.Lock()
				defer mu.Unlock()
				paths := seen
				seen = nil
				return paths
			}
			require.Equal(t, []string{"/gateway/chat/completions", "/gateway/v1/chat/completions"}, call(providers.EndpointChatCompletions))
			require.Equal(t, []string{"/gateway/v1/chat/completions"}, call(providers.EndpointChatCompletions))
			endpoint, want := providers.EndpointResponses, responsesPath
			if tc.routeMoves {
				mu.Lock()
				chatPath = "/gateway/chat/completions"
				want = chatPath
				mu.Unlock()
				endpoint = providers.EndpointChatCompletions
			}
			call(endpoint)
			assert.Equal(t, []string{want}, call(endpoint))
			if !tc.routeMoves {
				assert.Equal(t, []string{"/gateway/v1/chat/completions"}, call(providers.EndpointChatCompletions))
			}
		})
	}
}
