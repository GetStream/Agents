#ifdef RCT_NEW_ARCH_ENABLED

#if __has_include(<StreamAgentsSpec/StreamAgentsSpec.h>)
#import <StreamAgentsSpec/StreamAgentsSpec.h>
#elif __has_include("StreamAgentsSpec.h")
#import "StreamAgentsSpec.h"
#else
#error "Unable to find generated codegen spec header for StreamAgentsAgent."
#endif

// This install's identifier and the sign-ins of tool calls, for the agent views.
// The implementation lives in StreamAgentsAgentModule.swift.
@interface StreamAgentsAgent : NSObject <NativeStreamAgentsAgentSpec>
@end

#endif
