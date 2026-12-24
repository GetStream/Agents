package agent

// The tests in agent_test drive a native reply through these, since only they can build the
// real edges: socketedge and loopback import this package.
var (
	StartLateNativeReply      = startLateNativeReply
	PublishTheLateChunkAndCut = publishTheLateChunkAndCut
)

const ThirdOfTheLateReply = thirdOfTheLateReply
