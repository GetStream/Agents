package ttsrouter

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/gorilla/websocket"

	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts"
	"github.com/GetStream/Vision-Agents/acceleration/internal/tts/assemblyai"
)

func (s *TTSRouterSuite) TestAnAssemblyAIInstanceDialsTheSocketUnderItsBaseURL() {
	s.T().Setenv("ASSEMBLYAI_API_KEY", "test-key")
	paths := make(chan string, 1)
	upgrader := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths <- r.URL.Path
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteMessage(websocket.TextMessage, fmt.Appendf(nil,
			`{"type":"Begin","id":"session","expires_at":%d,"configuration":{"sample_rate":24000,`+
				`"encoding":"pcm_s16le","voice_id":"aai-montgomery","model":%q,"unknown_params":[]}}`,
			time.Now().Add(time.Hour).Unix(), assemblyai.DefaultModel))
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	s.T().Cleanup(server.Close)

	// router.yaml names a regional host as an https base URL; the test server speaks http,
	// which turns into ws the same way https turns into wss.
	provider, err := DefaultRegistry().Build(assemblyai.ProviderName, routing.Spec{
		Model:   assemblyai.DefaultModel,
		BaseURL: server.URL + "/",
	})
	s.Require().NoError(err)
	s.T().Cleanup(func() { _ = provider.Close() })
	s.Require().NoError(provider.Start(s.T().Context()))
	s.IsType(tts.Connected{}, <-provider.Events())
	s.Equal(assemblyai.Path, <-paths)

	s.Equal("wss://tts.eu.assemblyai.com", websocketBaseURL("https://tts.eu.assemblyai.com"))
}

func (s *TTSRouterSuite) TestAnAssemblyAISettingItCannotTakeIsTheCallersMistake() {
	s.T().Setenv("ASSEMBLYAI_API_KEY", "test-key")
	for name, spec := range map[string]routing.Spec{
		"language": {Model: assemblyai.DefaultModel, LanguageHints: []string{"pl"}},
		"voice":    {Model: assemblyai.DefaultModel, Voice: "NOpBlnGInO9m6vDvFkFC"},
	} {
		_, err := DefaultRegistry().Build(assemblyai.ProviderName, spec)
		s.Require().ErrorIs(err, assemblyai.ErrRefused, name)
		s.ErrorIs(err, routing.ErrRequest, name)
	}
}
