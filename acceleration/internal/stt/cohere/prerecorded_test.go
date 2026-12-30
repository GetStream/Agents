package cohere

import (
	_ "embed"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/providerfailure"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

//go:embed testdata/transcribe_verbose.json
var verboseResponse []byte

//go:embed testdata/transcribe_words.json
var wordsResponse []byte

// capturedUpload is what reached the transcriptions endpoint.
type capturedUpload struct {
	method        string
	path          string
	authorization string
	fields        map[string]string
	fileName      string
	fileBytes     []byte
	hasFile       bool
}

type CoherePrerecordedSuite struct {
	suite.Suite

	server *httptest.Server

	mu        sync.Mutex
	status    int
	response  []byte
	last      *capturedUpload
	fetches   int
	audio     []byte
	getStatus int
}

func TestCoherePrerecordedSuite(t *testing.T) {
	suite.Run(t, new(CoherePrerecordedSuite))
}

func (s *CoherePrerecordedSuite) SetupSuite() {
	s.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/audio.mp3" {
			s.mu.Lock()
			s.fetches++
			status := s.getStatus
			audio := s.audio
			s.mu.Unlock()
			w.WriteHeader(status)
			_, _ = w.Write(audio)
			return
		}

		capture := &capturedUpload{
			method:        r.Method,
			path:          r.URL.Path,
			authorization: r.Header.Get("Authorization"),
			fields:        map[string]string{},
		}
		reader, err := r.MultipartReader()
		if err == nil {
			for {
				part, err := reader.NextPart()
				if err != nil {
					break
				}
				data, _ := io.ReadAll(part)
				if part.FormName() == "file" {
					capture.hasFile = true
					capture.fileName = part.FileName()
					capture.fileBytes = data
				} else {
					capture.fields[part.FormName()] = string(data)
				}
				_ = part.Close()
			}
		}

		s.mu.Lock()
		s.last = capture
		status := s.status
		body := s.response
		s.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}))
}

func (s *CoherePrerecordedSuite) SetupTest() {
	s.T().Setenv(apiKeyEnvVar, "")

	s.mu.Lock()
	s.status = http.StatusOK
	s.response = verboseResponse
	s.last = nil
	s.fetches = 0
	s.audio = nil
	s.getStatus = http.StatusOK
	s.mu.Unlock()
}

func (s *CoherePrerecordedSuite) newPrerecorded(options PrerecordedOptions) *Prerecorded {
	if options.APIKey == "" {
		options.APIKey = "test-key"
	}
	if options.BaseURL == "" {
		options.BaseURL = s.server.URL + "/v2/audio/transcriptions"
	}
	if options.FetchClient == nil {
		options.FetchClient = s.server.Client()
	}
	provider, err := NewPrerecorded(options)
	s.Require().NoError(err)
	return provider
}

func (s *CoherePrerecordedSuite) lastUpload() *capturedUpload {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

func (s *CoherePrerecordedSuite) setResponse(status int, body []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = status
	s.response = body
}

func (s *CoherePrerecordedSuite) TestNewPrerecordedRequiresAnAPIKey() {
	_, err := NewPrerecorded(PrerecordedOptions{})
	s.ErrorContains(err, "cohere: api key is required (set COHERE_API_KEY)")
}

func (s *CoherePrerecordedSuite) TestNewPrerecordedFallsBackToTheEnvironment() {
	s.T().Setenv(apiKeyEnvVar, "env-key")

	provider, err := NewPrerecorded(PrerecordedOptions{})
	s.Require().NoError(err)
	s.Equal("env-key", provider.options.APIKey)
	s.Equal(PrerecordedModel, provider.Model())
	s.Equal(ProviderName, provider.Provider())
	s.Equal(DefaultTranscriptionsURL, provider.options.BaseURL)
}

func (s *CoherePrerecordedSuite) TestNewPrerecordedRefusesAURLWithoutAScheme() {
	_, err := NewPrerecorded(PrerecordedOptions{APIKey: "k", BaseURL: "api.cohere.com/v2/audio/transcriptions"})
	s.ErrorContains(err, "https://")
}

func (s *CoherePrerecordedSuite) TestAnAudioUploadSendsTheModelLanguageAndFile() {
	mp3 := []byte("ID3\x04\x00fake-mp3-audio")
	provider := s.newPrerecorded(PrerecordedOptions{})

	transcription, err := provider.Transcribe(s.T().Context(), stt.Recording{Audio: mp3, Languages: []string{"en"}})
	s.Require().NoError(err)

	upload := s.lastUpload()
	s.Require().NotNil(upload)
	s.Equal(http.MethodPost, upload.method)
	s.Equal("/v2/audio/transcriptions", upload.path)
	s.Equal("Bearer test-key", upload.authorization)
	s.Equal(PrerecordedModel, upload.fields["model"])
	s.Equal("en", upload.fields["language"])
	s.Equal("verbose_json", upload.fields["response_format"])
	s.NotContains(upload.fields, "timestamp_granularities[]")
	s.NotContains(upload.fields, "transcript_mode")
	s.True(upload.hasFile)
	s.Equal("audio.mp3", upload.fileName)
	s.Equal(mp3, upload.fileBytes)

	s.Equal("Good afternoon. Hi there.", transcription.Text)
	s.Equal("en", transcription.Language)
	s.Equal(int64(4320), transcription.AudioDurationMs)
	s.Empty(transcription.Words)
}

func (s *CoherePrerecordedSuite) TestWordTimingsAreAskedForOnlyWhenWordsAreWanted() {
	s.setResponse(http.StatusOK, wordsResponse)
	provider := s.newPrerecorded(PrerecordedOptions{})

	transcription, err := provider.Transcribe(s.T().Context(), stt.Recording{Audio: []byte("ID3fake"), Words: true})
	s.Require().NoError(err)

	upload := s.lastUpload()
	s.Require().NotNil(upload)
	s.Equal("word", upload.fields["timestamp_granularities[]"])
	s.Require().Len(transcription.Words, 2)
	s.Equal(stt.Word{Text: "Good", StartMs: 200, EndMs: 500}, transcription.Words[0])
	s.Equal(stt.Word{Text: "afternoon.", StartMs: 500, EndMs: 1400}, transcription.Words[1])
	s.Equal(int64(2400), transcription.AudioDurationMs)
}

func (s *CoherePrerecordedSuite) TestARecordingWithNoOrSeveralLanguagesLetsCohereDetectIt() {
	s.setResponse(http.StatusOK, []byte(`{"text":"Hola.","duration":1.0,"language":"auto","segments":[]}`))

	provider := s.newPrerecorded(PrerecordedOptions{})
	transcription, err := provider.Transcribe(s.T().Context(), stt.Recording{Audio: []byte("ID3fake")})
	s.Require().NoError(err)
	s.Equal("auto", s.lastUpload().fields["language"])
	s.Empty(transcription.Language, "auto is the request echoed back, not the language spoken")

	_, err = provider.Transcribe(s.T().Context(), stt.Recording{Audio: []byte("ID3fake"), Languages: []string{"en", "es"}})
	s.Require().NoError(err)
	s.Equal("auto", s.lastUpload().fields["language"])
}

func (s *CoherePrerecordedSuite) TestAVerbatimTranscriptAsksCohereToKeepFillerWords() {
	s.setResponse(http.StatusOK, []byte(`{"text":"Good, um, afternoon.","duration":2.0,"language":"en","segments":[]}`))

	transcription, err := s.newPrerecorded(PrerecordedOptions{}).Transcribe(s.T().Context(),
		stt.Recording{Audio: []byte("ID3fake"), FillerWords: true})
	s.Require().NoError(err)

	s.Equal("verbatim", s.lastUpload().fields["transcript_mode"])
	s.Equal("Good, um, afternoon.", transcription.Text)
}

func (s *CoherePrerecordedSuite) TestARecordingGivenByURLIsFetchedAndUploaded() {
	audio := []byte("ID3\x04\x00fetched-mp3")
	s.mu.Lock()
	s.audio = audio
	s.mu.Unlock()

	provider := s.newPrerecorded(PrerecordedOptions{})
	_, err := provider.Transcribe(s.T().Context(), stt.Recording{URL: s.server.URL + "/audio.mp3"})
	s.Require().NoError(err)

	s.mu.Lock()
	s.Equal(1, s.fetches)
	s.mu.Unlock()
	upload := s.lastUpload()
	s.Require().NotNil(upload)
	s.Equal(audio, upload.fileBytes)
	s.Equal("audio.mp3", upload.fileName)
}

func (s *CoherePrerecordedSuite) TestAURLThatCannotBeFetchedStopsBeforeCohereIsAsked() {
	s.mu.Lock()
	s.getStatus = http.StatusNotFound
	s.mu.Unlock()

	_, err := s.newPrerecorded(PrerecordedOptions{}).Transcribe(s.T().Context(),
		stt.Recording{URL: s.server.URL + "/audio.mp3"})
	s.ErrorContains(err, "404 Not Found")
	s.ErrorIs(err, routing.ErrRequest, "the caller's URL failing is their request to fix")
	s.Nil(s.lastUpload())
	_, vendor := errors.AsType[*providerfailure.Error](err)
	s.False(vendor, "the caller's URL failing is not Cohere's failure")
}

func (s *CoherePrerecordedSuite) TestAnUnreachableOrMalformedRecordingURLIsTheCallersToFix() {
	closed := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	closed.Close()
	provider := s.newPrerecorded(PrerecordedOptions{FetchClient: closed.Client()})

	_, err := provider.Transcribe(s.T().Context(), stt.Recording{URL: closed.URL + "/audio.mp3"})
	s.Require().Error(err)
	s.ErrorIs(err, routing.ErrRequest)
	s.ErrorContains(err, "fetch recording")

	_, err = provider.Transcribe(s.T().Context(), stt.Recording{URL: "http://[::1"})
	s.Require().Error(err)
	s.ErrorIs(err, routing.ErrRequest)
	s.ErrorContains(err, "recording url")
	s.Nil(s.lastUpload())
}

func (s *CoherePrerecordedSuite) TestARecordingLargerThanTheLimitIsRefused() {
	s.mu.Lock()
	s.audio = []byte("ID3\x04\x00this-is-more-than-four-bytes")
	s.mu.Unlock()

	provider := s.newPrerecorded(PrerecordedOptions{})
	provider.maxBytes = 4

	_, err := provider.Transcribe(s.T().Context(), stt.Recording{URL: s.server.URL + "/audio.mp3"})
	s.ErrorContains(err, "larger than")
	s.ErrorIs(err, routing.ErrRequest)
	s.Nil(s.lastUpload())
}

func (s *CoherePrerecordedSuite) TestANon200AnswerIsAFailureOfTheVendor() {
	s.setResponse(http.StatusBadRequest, []byte(`{"message":"invalid model"}`))

	_, err := s.newPrerecorded(PrerecordedOptions{}).Transcribe(s.T().Context(), stt.Recording{Audio: []byte("ID3fake")})
	s.ErrorContains(err, "400 Bad Request")
	s.ErrorContains(err, "invalid model")
	_, vendor := errors.AsType[*providerfailure.Error](err)
	s.True(vendor, "the error is %v", err)
}

func (s *CoherePrerecordedSuite) TestAnInvalidRecordingIsRefusedBeforeDialing() {
	_, err := s.newPrerecorded(PrerecordedOptions{}).Transcribe(s.T().Context(), stt.Recording{})
	s.ErrorContains(err, "source must have url or audio")
	s.Nil(s.lastUpload())
}

func (s *CoherePrerecordedSuite) TestTheAudioFilenameFollowsTheContainerHeader() {
	s.Equal("audio.wav", audioFilename([]byte("RIFF\x00\x00\x00\x00WAVEfmt ")))
	s.Equal("audio.flac", audioFilename([]byte("fLaC\x00")))
	s.Equal("audio.ogg", audioFilename([]byte("OggS\x00")))
	s.Equal("audio.mp3", audioFilename([]byte("ID3\x04")))
	s.Equal("audio.webm", audioFilename([]byte{0x1a, 0x45, 0xdf, 0xa3}))
	s.Equal("audio.m4a", audioFilename([]byte("\x00\x00\x00\x18ftypM4A ")))
}
