package sessions

import (
	"testing"

	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/deps"
	"github.com/GetStream/Vision-Agents/acceleration/internal/audiofloor"
)

type DepsSuite struct {
	suite.Suite
}

func TestDepsSuite(t *testing.T) {
	suite.Run(t, new(DepsSuite))
}

// A deployment without a chorus-asr server still opens sessions. A panic would break it.
func (s *DepsSuite) TestAnUnwiredAudioFloorIsNil() {
	s.Nil(Deps{}.AudioFloor())
}

// A getter that answered nothing would turn floor-control checks off on a deployment that has them.
func (s *DepsSuite) TestAudioFloorIsTheOneThatWasWired() {
	client := new(audiofloor.Client)

	s.Same(client, NewDeps(deps.Container{}, client).AudioFloor())
}
