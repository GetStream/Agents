#ifdef RCT_NEW_ARCH_ENABLED

#import <React/RCTEventEmitter.h>

#if __has_include(<StreamAgentsSpec/StreamAgentsSpec.h>)
#import <StreamAgentsSpec/StreamAgentsSpec.h>
#elif __has_include("StreamAgentsSpec.h")
#import "StreamAgentsSpec.h"
#else
#error "Unable to find generated codegen spec header for StreamAgentsCameraFrames."
#endif

// Samples a local video track of the call for the agent, as the Swift SDK's `VoiceSession` does
// through Stream Video's video filter. These files are only compiled when the app has Stream
// Video's WebRTC (`stream-react-native-webrtc`), whose module holds the track.
@interface StreamAgentsCameraFrames : RCTEventEmitter <NativeStreamAgentsCameraFramesSpec>
@end

#endif
