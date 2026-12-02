package agent

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/GetStream/Vision-Agents/acceleration/internal/harness"
)

func TestSecondOpinionSkipsConfidentIgnore(t *testing.T) {
	a := &Agent{
		audioFloor: &audioFloor{
			confidence: map[string]float64{"cand-1": confidentIgnore},
		},
	}
	confident := harness.Decided{
		CandidateID: "cand-1",
		Ruler:       harness.Heard,
		Disposition: harness.Ignore,
	}
	require.False(t, a.secondOpinion(nil, confident))
	require.Empty(t, a.audioFloor.confidence, "consumed once checked")
}
