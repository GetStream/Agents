package sessions

import (
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/deps"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/sessions/controller"
	"github.com/GetStream/Vision-Agents/acceleration/internal/audiofloor"
)

// Deps holds what the session feature runs on: the core process container plus the session-specific layers.
type Deps struct {
	deps.Container
	audioFloor *audiofloor.Client
}

// NewDeps builds the session feature's Deps. audioFloor may be nil.
func NewDeps(container deps.Container, audioFloor *audiofloor.Client) Deps {
	return Deps{Container: container, audioFloor: audioFloor}
}

// AudioFloor is the chorus-asr client, or nil on a deployment that has no chorus-asr server.
func (d Deps) AudioFloor() *audiofloor.Client {
	return d.audioFloor
}

var _ controller.Deps = Deps{}
