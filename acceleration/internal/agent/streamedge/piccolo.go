package streamedge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/GetStream/PiccoloRTC/go/piccolo"
	rtc "github.com/GetStream/getstream-go-webrtc"
	"github.com/GetStream/getstream-go-webrtc/coordinator"
	"github.com/GetStream/getstream-go-webrtc/coordinator/models"
	sfu_models "github.com/GetStream/protocol/protobuf/video/sfu/models"
	"github.com/pion/interceptor"
	"github.com/pion/rtp"
	"golang.org/x/net/publicsuffix"

	"github.com/GetStream/Vision-Agents/acceleration/internal/agent"
	"github.com/GetStream/Vision-Agents/acceleration/internal/goroutine"
	"github.com/GetStream/Vision-Agents/acceleration/internal/stt"
)

// Transport selects how an Edge connects to a Stream SFU.
type Transport string

const (
	// TransportWebRTC joins over WebRTC through getstream-go-webrtc.
	TransportWebRTC Transport = "webrtc"
	// TransportPiccolo joins over PiccoloRTC (QUIC with TLS/TCP and WSS fallback).
	TransportPiccolo Transport = "piccolo"
	// TransportAuto tries PiccoloRTC first and falls back to WebRTC on non-fatal refusal.
	TransportAuto Transport = "auto"
)

const (
	// piccoloInboundQueue bounds packets buffered between Piccolo's media goroutine and each
	// track's Opus decoder so a slow decoder drops audio rather than stalling the transport.
	piccoloInboundQueue = 32
	// piccoloLeaveTimeout caps the final Leave handshake so a dead SFU cannot hang shutdown.
	piccoloLeaveTimeout = 5 * time.Second
	// piccoloMaxRetries caps reconnect attempts on the same SFU URL so a dead edge yields
	// back to the caller instead of redialing forever.
	piccoloMaxRetries = 5
	// piccoloWatchPoll balances prompt keypad registration against idle CPU while waiting
	// for the coordinator websocket connection id.
	piccoloWatchPoll = 25 * time.Millisecond
	// piccoloWatchRetries caps consecutive WatchCall retries on a healthy websocket so
	// transient coordinator errors do not drop keypad events silently.
	piccoloWatchRetries = 3
)

// piccoloDTXFrame is a 1-byte Opus DTX marker handed to WriteOpus during comfort-silence
// gaps because PiccoloRTC only suppresses repeated DTX markers of length one or less.
var piccoloDTXFrame = []byte{0xf8}

type piccoloTrackKey struct {
	sessionID     string
	participantID uint32
	trackID       uint32
}

type piccoloParticipant struct {
	participantID uint32
	model         *sfu_models.Participant
}

type piccoloTrack struct {
	listenKey string
	src       *piccoloRTPSource
	stop      chan struct{}
}

// piccoloRTPSource bridges pushed RTP packets from Piccolo's media callback into the pull-based
// audiortc.RTPSource that opusFrameReader and mediaQuality already consume.
type piccoloRTPSource struct {
	ch     chan *rtp.Packet
	mu     sync.Mutex
	closed bool
}

func newPiccoloRTPSource(capacity int) *piccoloRTPSource {
	return &piccoloRTPSource{ch: make(chan *rtp.Packet, capacity)}
}

func (s *piccoloRTPSource) push(pkt *rtp.Packet) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	select {
	case s.ch <- pkt:
	default:
		// A full queue drops the newest packet because Piccolo's media goroutine must not block.
	}
}

func (s *piccoloRTPSource) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	close(s.ch)
}

func (s *piccoloRTPSource) ReadRTP() (*rtp.Packet, interceptor.Attributes, error) {
	pkt, ok := <-s.ch
	if !ok {
		return nil, nil, io.EOF
	}
	return pkt, nil, nil
}

// piccoloTarget returns a Piccolo dial target and host from coordinator SFU credentials.
// Plaintext schemes keep their scheme so local endpoints bypass TLS, while wss and https
// return host:port so piccolo.DefaultConnector runs QUIC, TLS/TCP, and WSS fallback.
func piccoloTarget(server models.SFUResponse) (target, host string, err error) {
	for _, raw := range []string{server.WsEndpoint, server.URL} {
		if raw == "" {
			continue
		}
		u, parseErr := url.Parse(raw)
		if parseErr != nil {
			continue
		}
		h := u.Hostname()
		if h == "" {
			continue
		}
		port := u.Port()
		scheme := strings.ToLower(u.Scheme)
		if port == "" {
			if scheme == "http" || scheme == "ws" {
				port = "80"
			} else {
				port = "443"
			}
		}
		addr := net.JoinHostPort(h, port)
		if scheme == "ws" || scheme == "http" {
			return "ws://" + addr + "/signal/v2", h, nil
		}
		return addr, h, nil
	}
	return "", "", errors.New("coordinator returned an sfu with no address")
}

// allowSameSFUDomain restricts Piccolo migrations and credential refreshes to the initial SFU
// host or another host in the same registrable domain so redirects cannot steal fresh tokens.
func allowSameSFUDomain(initialHost string) func(string) bool {
	base := normalizeHost(initialHost)
	baseDomain := registrableDomain(base)
	return func(target string) bool {
		var h string
		if strings.Contains(target, "://") {
			u, err := url.Parse(target)
			if err != nil {
				return false
			}
			h = u.Hostname()
		} else {
			var err error
			h, _, err = net.SplitHostPort(target)
			if err != nil {
				return false
			}
		}
		h = normalizeHost(h)
		if h == "" {
			return false
		}
		if h == base {
			return true
		}
		return baseDomain != "" && registrableDomain(h) == baseDomain
	}
}

func normalizeHost(h string) string {
	return strings.TrimSuffix(strings.ToLower(h), ".")
}

func registrableDomain(host string) string {
	if host == "" {
		return ""
	}
	if _, err := netip.ParseAddr(host); err == nil {
		return ""
	}
	etld, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return ""
	}
	return etld
}

func (e *Edge) joinPiccolo(ctx context.Context) error {
	started := time.Now()
	client, err := e.connect()
	if err != nil {
		return err
	}
	e.mu.Lock()
	if e.piccoloTracks == nil {
		e.piccoloTracks = map[piccoloTrackKey]*piccoloTrack{}
		e.piccoloParticipants = map[string]piccoloParticipant{}
		e.piccoloByPID = map[uint32]stt.Participant{}
	}
	e.mu.Unlock()

	candidates, err := e.piccoloCandidates(ctx, client)
	if err != nil {
		// Close on failure because callers are not required to call Leave after a failed Join.
		_ = client.Close()
		return err
	}

	var lastErr error
	for _, cand := range candidates {
		target, host, tErr := piccoloTarget(cand.Server)
		if tErr != nil {
			lastErr = tErr
			continue
		}
		pcall, unsub, jErr := e.tryPiccoloCandidate(ctx, client, cand, target, host)
		if jErr != nil {
			lastErr = jErr
			if ctx.Err() != nil || errors.Is(jErr, piccolo.ErrUnauthorized) {
				break
			}
			continue
		}

		agent.StartupOf(ctx).Connected(time.Now())
		pumpDone := make(chan struct{})
		e.mu.Lock()
		if e.left {
			e.mu.Unlock()
			unsub()
			e.resetPiccoloAttempt()
			leaveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), piccoloLeaveTimeout)
			// Best-effort cleanup because Leave already began while Join was completing.
			_ = pcall.Leave(leaveCtx)
			cancel()
			// Close the coordinator client because Leave ran before it was stored on e.
			_ = client.Close()
			if err := ctx.Err(); err != nil {
				return err
			}
			return context.Canceled
		}
		e.client = client
		e.pcall = pcall
		e.piccoloSFU = agent.SFU{Edge: cand.Server.EdgeName, Host: host}
		e.piccoloPumpDone = pumpDone
		e.unregisters = append(e.unregisters, unsub)
		e.piccoloReady = true
		e.mu.Unlock()

		if e.options.Keypad {
			unhearKeys := e.listenForKeys(client.Call(e.options.CallType, e.options.CallID))
			e.mu.Lock()
			e.unregisters = append(e.unregisters, unhearKeys)
			e.mu.Unlock()
			goroutine.Go(ctx, func() { e.watchCoordinatorCall(ctx, client) })
		}

		// Report participants already in the call before Join returns so an agent
		// answering a waiting caller knows they are present right away.
		e.syncPiccoloParticipants(pcall.Participants())
		goroutine.Go(ctx, func() { e.pumpPiccoloSpeaker(ctx, pcall, pumpDone) })

		sfu := e.SFU()
		transport := pcall.Client().Transport()
		e.logger.Info("call connection timing",
			"transport", transport,
			"join_ms", float64(time.Since(started).Microseconds())/1000)
		e.logger.Info("joined the call", "user", e.options.User.ID, "transport", transport)
		e.logger.Info("joined an sfu", "sfu_edge", sfu.Edge, "sfu_host", sfu.Host)
		return nil
	}
	// Close on failure because callers are not required to call Leave after a failed Join.
	_ = client.Close()
	if lastErr == nil {
		lastErr = errors.New("no sfu candidates returned")
	}
	return e.joinErr(lastErr)
}

func (e *Edge) tryPiccoloCandidate(
	ctx context.Context,
	client *rtc.Client,
	cand models.SFUCandidate,
	target, host string,
) (*piccolo.Call, func(), error) {
	create := true
	refreshReq := models.JoinCallRequest{Create: &create, Location: rtc.LocationAuto}
	var joined atomic.Bool
	tokens := piccolo.TokenFunc(func(rCtx context.Context) ([]byte, error) {
		// Reuse the candidate token during initial Join retries so a dead edge does not
		// trigger extra coordinator /join calls before moving to the next candidate.
		if !joined.Load() {
			return []byte(cand.Token), nil
		}
		resp, err := client.JoinCall(rCtx, e.options.CallType, e.options.CallID, refreshReq)
		if err != nil {
			return nil, e.joinErr(err)
		}
		return []byte(resp.Credentials.Token), nil
	})
	pcall := piccolo.NewCall(piccolo.CallConfig{
		URL:             target,
		CallCID:         e.options.CallType + ":" + e.options.CallID,
		Tokens:          tokens,
		Connector:       e.options.piccoloConnector,
		IncludeMetadata: true,
		AllowMigrate:    allowSameSFUDomain(host),
		Audio:           piccolo.CallAudioConfig{Publish: true},
		MaxRetries:      piccoloMaxRetries,
	})
	unsubAudio := pcall.Audio.OnAudio(e.onPiccoloAudio)
	unsubParts := pcall.OnParticipants(e.syncPiccoloParticipants)
	unsub := func() {
		unsubAudio()
		unsubParts()
	}
	if err := pcall.Join(ctx); err != nil {
		unsub()
		e.resetPiccoloAttempt()
		leaveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), piccoloLeaveTimeout)
		// Best-effort cleanup of a failed attempt whose error is already being returned.
		_ = pcall.Leave(leaveCtx)
		cancel()
		return nil, nil, err
	}
	joined.Store(true)
	return pcall, unsub, nil
}

func (e *Edge) stopPiccoloTracksLocked() []*piccoloTrack {
	if len(e.piccoloTracks) == 0 {
		return nil
	}
	tracks := make([]*piccoloTrack, 0, len(e.piccoloTracks))
	for key, tr := range e.piccoloTracks {
		delete(e.piccoloTracks, key)
		delete(e.listening, tr.listenKey)
		close(tr.stop)
		tracks = append(tracks, tr)
	}
	return tracks
}

func (e *Edge) resetPiccoloAttempt() {
	e.mu.Lock()
	e.piccoloReady = false
	tracks := e.stopPiccoloTracksLocked()
	clear(e.piccoloParticipants)
	clear(e.piccoloByPID)
	clear(e.present)
	clear(e.people)
	clear(e.hungUp)
	e.mu.Unlock()
	for _, tr := range tracks {
		tr.src.close()
	}
}

func (e *Edge) piccoloCandidates(ctx context.Context, client *rtc.Client) ([]models.SFUCandidate, error) {
	create := true
	req := models.JoinCallRequest{Create: &create, Location: rtc.LocationAuto}
	resp, err := client.FastJoinCall(ctx, e.options.CallType, e.options.CallID, req)
	if err == nil && len(resp.Candidates) > 0 {
		return resp.Candidates, nil
	}
	if err != nil {
		if videoOff(err) || ctx.Err() != nil || !coordinator.IsFastJoinUnavailable(err) {
			return nil, e.joinErr(err)
		}
	}
	joined, err := client.JoinCall(ctx, e.options.CallType, e.options.CallID, req)
	if err != nil {
		return nil, e.joinErr(err)
	}
	return []models.SFUCandidate{{Server: joined.Credentials.Server, Token: joined.Credentials.Token}}, nil
}

func (e *Edge) pumpPiccoloSpeaker(ctx context.Context, pcall *piccolo.Call, done chan struct{}) {
	defer close(done)
	ticker := time.NewTicker(opusFrameDuration)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.leftDone:
			return
		case <-ticker.C:
			sample, err := e.speaker.NextSample(ctx)
			if err != nil {
				return
			}
			payload := sample.Data
			if len(payload) == 0 {
				payload = piccoloDTXFrame
			}
			pcall.Audio.WriteOpus(payload, 0)
		}
	}
}

func (e *Edge) onPiccoloAudio(pkt piccolo.InboundAudioPacket) {
	participant := e.resolvePiccoloParticipant(pkt)
	// Ignore packets arriving before participant metadata is known so tracks never bind
	// permanently to an empty participant or bypass self-user and echo-cancellation checks.
	if participant.UserID == "" || participant.UserID == e.options.User.ID {
		return
	}
	rtpPkt := &rtp.Packet{
		Header: rtp.Header{
			Version:        2,
			Marker:         pkt.Marker,
			PayloadType:    pkt.PayloadType,
			SequenceNumber: pkt.Seq,
			Timestamp:      pkt.Timestamp,
			SSRC:           pkt.SSRC,
		},
		Payload: pkt.Payload,
	}

	key := piccoloTrackKey{
		sessionID:     participant.ID,
		participantID: pkt.Route.ParticipantID,
		trackID:       pkt.Route.TrackID,
	}
	e.mu.Lock()
	if e.left || !e.piccoloReady {
		e.mu.Unlock()
		return
	}
	tr, ok := e.piccoloTracks[key]
	if ok {
		e.mu.Unlock()
		tr.src.push(rtpPkt)
		return
	}
	e.mu.Unlock()

	src := newPiccoloRTPSource(piccoloInboundQueue)
	stream := e.quality.inbound(src, opusSampleRate)
	reader, err := newOpusFrameReader(stream, opusSampleRate)
	if err != nil {
		e.logger.Error("could not decode a participant's audio",
			"participant", participant.UserID, "error", err)
		return
	}

	stop := make(chan struct{})
	listenKey := fmt.Sprintf("piccolo:%s:%d:%d", key.sessionID, key.participantID, key.trackID)
	e.mu.Lock()
	if e.left || !e.piccoloReady {
		e.mu.Unlock()
		// Close the unused decoder created off-lock because the edge is leaving or uncommitted.
		_ = reader.Close()
		return
	}
	if existing, exists := e.piccoloTracks[key]; exists {
		e.mu.Unlock()
		// Close the duplicate decoder created off-lock because another goroutine registered first.
		_ = reader.Close()
		existing.src.push(rtpPkt)
		return
	}
	tr = &piccoloTrack{listenKey: listenKey, src: src, stop: stop}
	e.piccoloTracks[key] = tr
	e.listening[listenKey] = stop
	e.mu.Unlock()

	e.quality.listening(stream)
	goroutine.Go(e.ctx, func() {
		defer func() {
			e.mu.Lock()
			if e.piccoloTracks[key] == tr {
				delete(e.piccoloTracks, key)
			}
			if e.listening[listenKey] == stop {
				delete(e.listening, listenKey)
			}
			e.mu.Unlock()
		}()
		e.hearFrames(reader, stream, participant, stop)
	})
	tr.src.push(rtpPkt)
}

func (e *Edge) resolvePiccoloParticipant(pkt piccolo.InboundAudioPacket) stt.Participant {
	if pkt.Participant != nil {
		return stt.Participant{
			ID:     pkt.Participant.SessionID,
			UserID: pkt.Participant.UserID,
			Name:   pkt.Participant.Metadata.GetName(),
		}
	}
	e.mu.Lock()
	p := e.piccoloByPID[pkt.Route.ParticipantID]
	e.mu.Unlock()
	return p
}

func (e *Edge) syncPiccoloParticipants(parts []piccolo.ParticipantView) {
	seen := make(map[string]piccoloParticipant, len(parts))
	byPID := make(map[uint32]stt.Participant, len(parts))
	for _, p := range parts {
		if p.SessionID == "" || p.UserID == e.options.User.ID {
			continue
		}
		name := p.Metadata.GetName()
		seen[p.SessionID] = piccoloParticipant{
			participantID: p.ParticipantID,
			model: &sfu_models.Participant{
				UserId:    p.UserID,
				SessionId: p.SessionID,
				Name:      name,
			},
		}
		byPID[p.ParticipantID] = stt.Participant{
			ID:     p.SessionID,
			UserID: p.UserID,
			Name:   name,
		}
	}

	// Serialize roster diffs and emissions so concurrent Join and OnParticipants calls
	// cannot emit a departure before the matching arrival.
	e.piccoloRosterMu.Lock()
	defer e.piccoloRosterMu.Unlock()

	e.mu.Lock()
	if e.left || !e.piccoloReady {
		// Still keep participant lookup tables fresh before commit so early audio resolves
		// identity cleanly without leaking attendance or echo counts from a failed attempt.
		if !e.left {
			e.piccoloByPID = byPID
		}
		e.mu.Unlock()
		return
	}
	prev := e.piccoloParticipants
	e.piccoloParticipants = seen
	e.piccoloByPID = byPID
	var departed []*piccoloTrack
	for sid := range prev {
		if _, stays := seen[sid]; stays {
			continue
		}
		for key, tr := range e.piccoloTracks {
			if key.sessionID == sid {
				delete(e.piccoloTracks, key)
				delete(e.listening, tr.listenKey)
				close(tr.stop)
				departed = append(departed, tr)
			}
		}
	}
	e.mu.Unlock()

	for _, tr := range departed {
		tr.src.close()
	}
	for _, cur := range seen {
		e.report(cur.model, true)
	}
	for sid, old := range prev {
		if _, stays := seen[sid]; !stays {
			e.report(old.model, false)
		}
	}
}

func (e *Edge) watchCoordinatorCall(ctx context.Context, client *rtc.Client) {
	watchCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	goDone := make(chan struct{})
	defer close(goDone)
	goroutine.Go(ctx, func() {
		select {
		case <-e.leftDone:
			cancel()
		case <-goDone:
		}
	})

	var lastConnID string
	for {
		var connID string
		ticker := time.NewTicker(piccoloWatchPoll)
		for connID == "" {
			if id := client.ConnectionID.Load(); id != "" && id != lastConnID {
				connID = id
				break
			}
			select {
			case <-watchCtx.Done():
				ticker.Stop()
				return
			case <-e.leftDone:
				ticker.Stop()
				return
			case <-ticker.C:
			}
		}
		ticker.Stop()
		lastConnID = connID

		var lastErr error
		for attempt := 0; attempt < piccoloWatchRetries; attempt++ {
			if err := client.WatchCall(watchCtx, e.options.CallType, e.options.CallID, connID); err != nil {
				lastErr = err
				timer := time.NewTimer(time.Duration(attempt+1) * 100 * time.Millisecond)
				select {
				case <-watchCtx.Done():
					timer.Stop()
					return
				case <-e.leftDone:
					timer.Stop()
					return
				case <-timer.C:
				}
				continue
			}
			lastErr = nil
			break
		}
		if lastErr != nil {
			e.logger.Debug("could not watch call for keypad events", "error", lastErr)
		}
		disconnected := client.Disconnected()
		if disconnected == nil {
			return
		}
		select {
		case <-watchCtx.Done():
			return
		case <-e.leftDone:
			return
		case <-disconnected:
		}
	}
}
