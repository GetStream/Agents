package actingfor_test

import (
	"context"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/stretchr/testify/suite"

	"github.com/GetStream/Vision-Agents/acceleration/internal/api/actingfor"
	"github.com/GetStream/Vision-Agents/acceleration/internal/api/reqctx"
	"github.com/GetStream/Vision-Agents/acceleration/internal/routing"
)

type RefuseSuite struct {
	suite.Suite
}

func TestRefuseSuite(t *testing.T) {
	suite.Run(t, new(RefuseSuite))
}

// The switch counts the requests it would refuse, which decides when it is turned on. A backend acting for an
// ordinary user is not one of them, so it must not be counted.
func (s *RefuseSuite) TestOnlyAReservedActingForIDIsCountedWhileTheSwitchIsOff() {
	app := "actingfor-" + s.T().Name()
	acting := func(userID string) context.Context {
		ctx := reqctx.WithCustomer(reqctx.WithServerSide(context.Background(), true), app)
		return routing.WithCaller(ctx, routing.Caller{UserID: userID, ServerSide: true})
	}

	_, refused := actingfor.Refuse(acting("alice"), "CreateSession")
	s.False(refused)
	s.Zero(s.counted(app))

	_, refused = actingfor.Refuse(acting("!anon"), "CreateSession")
	s.False(refused)
	s.Equal(1.0, s.counted(app))
}

// counted is the switch's count of would-change requests of app.
func (s *RefuseSuite) counted(app string) float64 {
	families, err := prometheus.DefaultGatherer.Gather()
	s.Require().NoError(err)
	var total float64
	for _, family := range families {
		if family.GetName() != "router_security_would_change_total" {
			continue
		}
		for _, metric := range family.GetMetric() {
			labels := map[string]string{}
			for _, label := range metric.GetLabel() {
				labels[label.GetName()] = label.GetValue()
			}
			if labels["switch"] == actingfor.Switch.Name && labels["app_id"] == app {
				total += metric.GetCounter().GetValue()
			}
		}
	}
	return total
}
